package ivr

import (
	"context"
	"log"
	"os"
	"time"
)

// sipLookupPort runs the unified location lookup over a SIP call's RTP stream.
type sipLookupPort struct {
	call *sipCall
}

func (p sipLookupPort) Prompt(ctx context.Context, menuID string, lineKey string, values map[string]string, onset <-chan time.Time) lookupInput {
	c := p.call
	promptValues := c.service.promptValues(values)
	audio, ok := c.service.staticPromptAudio(menuID, lineKey, promptValues)
	if !ok {
		var err error
		audio, err = c.service.cache.GetPromptWithPolicy(ctx, menuID, lineKey, promptValues, c.service.defaultPlaybackPolicy(), false)
		if err != nil {
			log.Printf("IVR SIP lookup prompt %s/%s unavailable: %v", menuID, lineKey, err)
			return lookupInput{}
		}
	}
	raw, err := os.ReadFile(c.cachedAudioPath(audio))
	if err != nil {
		return lookupInput{}
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for offset := 0; offset < len(raw) && ctx.Err() == nil; offset += sipPacketSamples {
		frame := c.audioCodec.silenceFrame()
		copy(frame, raw[offset:minInt(offset+sipPacketSamples, len(raw))])
		c.sendRTP(frame)
		select {
		case <-ctx.Done():
			return lookupInput{}
		case at := <-onset:
			if !at.IsZero() {
				return lookupInput{voice: true, onset: at}
			}
		case digit := <-c.digits:
			if validDTMFDigit(digit) {
				return lookupInput{digit: digit}
			}
		case <-ticker.C:
		}
	}
	return lookupInput{}
}

func (p sipLookupPort) Say(_ context.Context, menuID string, lineKey string, values map[string]string) {
	p.call.playPrompt(menuID, lineKey, values)
}

func (p sipLookupPort) Ask(_ context.Context, lineKey string, text string, timeout time.Duration) (string, bool) {
	return p.call.promptTextAndWaitDigit(lineKey, text, timeout)
}

func (p sipLookupPort) Digits() <-chan string { return p.call.digits }

func (p sipLookupPort) StartVoice() <-chan pcmFrame { return p.call.beginVoiceCapture() }

func (p sipLookupPort) StopVoice() { p.call.endVoiceCapture() }
