package ivr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type twilioStreamMessage struct {
	Event          string `json:"event"`
	SequenceNumber string `json:"sequenceNumber"`
	StreamSID      string `json:"streamSid"`
	Protocol       string `json:"protocol"`
	Version        string `json:"version"`
	Start          struct {
		AccountSID       string            `json:"accountSid"`
		CallSID          string            `json:"callSid"`
		StreamSID        string            `json:"streamSid"`
		Tracks           []string          `json:"tracks"`
		CustomParameters map[string]string `json:"customParameters"`
		MediaFormat      struct {
			Encoding   string `json:"encoding"`
			SampleRate int    `json:"sampleRate"`
			Channels   int    `json:"channels"`
		} `json:"mediaFormat"`
	} `json:"start"`
	Media struct {
		Track     string `json:"track"`
		Chunk     string `json:"chunk"`
		Timestamp string `json:"timestamp"`
		Payload   string `json:"payload"`
	} `json:"media"`
	DTMF struct {
		Track string `json:"track"`
		Digit string `json:"digit"`
	} `json:"dtmf"`
	Mark struct {
		Name string `json:"name"`
	} `json:"mark"`
}

type twilioMediaConnection struct {
	service    *Service
	ws         *websocket.Conn
	streamSID  string
	startedAt  time.Time
	frames     chan pcmFrame
	digits     chan string
	marks      chan string
	writeMu    sync.Mutex
	promptPCMU func(context.Context, string, string, string) ([]byte, error)
	textPCMU   func(context.Context, string, string, string) ([]byte, error)
}

func (s *Service) handleTwilioMedia(writer http.ResponseWriter, request *http.Request) {
	if s == nil || s.twilio == nil || s.searchIndex == nil || !s.cfg.IVR.Search.enabled() {
		http.Error(writer, "Twilio location search is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !s.twilio.validateWebSocket(request) {
		http.Error(writer, "invalid Twilio signature", http.StatusForbidden)
		return
	}
	select {
	case s.twilio.streams <- struct{}{}:
		defer func() { <-s.twilio.streams }()
	default:
		http.Error(writer, "too many Twilio streams", http.StatusServiceUnavailable)
		return
	}
	connection, err := websocket.Accept(writer, request, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	connection.SetReadLimit(s.cfg.IVR.Twilio.MaxMessageBytes)
	defer connection.Close(websocket.StatusNormalClosure, "search complete")

	ctx := context.Background()
	if s.ctx != nil {
		ctx = s.ctx
	}
	maxCall := time.Duration(s.cfg.IVR.MaxCallSeconds) * time.Second
	if maxCall <= 0 {
		maxCall = 11 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, maxCall)
	defer cancel()
	startCtx, cancelStart := context.WithTimeout(ctx, 5*time.Second)
	start, session, err := s.readTwilioStreamStart(startCtx, connection)
	cancelStart()
	if err != nil {
		_ = connection.Close(websocket.StatusPolicyViolation, "invalid stream start")
		return
	}
	media := &twilioMediaConnection{
		service: s, ws: connection, streamSID: start.StreamSID, startedAt: time.Now(),
		frames: make(chan pcmFrame, 64), digits: make(chan string, 16), marks: make(chan string, 16),
	}
	readerCtx, stopReader := context.WithCancel(ctx)
	defer stopReader()
	readerDone := make(chan error, 1)
	go func() { readerDone <- media.readLoop(readerCtx, start.SequenceNumber) }()

	port := twilioLookupPort{conn: media, language: session.Language}
	location, outcome := s.runLocationLookup(ctx, port, lookupRequest{
		Language: session.Language, Selector: session.Region, CallerProvince: session.callerProvince,
	})
	var packages []string
	switch outcome {
	case lookupFound:
	case lookupGeophysical:
		feed, feedErr := s.defaultFeedLocation()
		if feedErr != nil {
			stopReader()
			return
		}
		feed.Language = fallbackText(session.Language, feed.Language)
		location, packages = feed, []string{"geophysical_alert"}
	default:
		stopReader()
		return
	}
	resultToken, err := s.twilio.storeResult(session, location, packages)
	if err != nil {
		return
	}
	redirectCtx, cancelRedirect := context.WithTimeout(ctx, 15*time.Second)
	err = s.twilio.redirector.Redirect(redirectCtx, session.AccountSID, session.CallSID, s.twilioResultURL(resultToken))
	cancelRedirect()
	if err != nil {
		return
	}
	stopReader()
	select {
	case <-readerDone:
	case <-time.After(100 * time.Millisecond):
	}
}

func (s *Service) readTwilioStreamStart(ctx context.Context, connection *websocket.Conn) (twilioStreamMessage, *twilioPendingSession, error) {
	message, err := readTwilioMessage(ctx, connection)
	if err != nil || message.Event != "connected" || message.Protocol != "Call" {
		return twilioStreamMessage{}, nil, fmt.Errorf("missing connected event")
	}
	message, err = readTwilioMessage(ctx, connection)
	if err != nil || message.Event != "start" {
		return twilioStreamMessage{}, nil, fmt.Errorf("missing start event")
	}
	start := message.Start
	if message.StreamSID == "" || start.StreamSID != message.StreamSID || !validTwilioSID(start.StreamSID, "MZ") || start.AccountSID != s.twilio.accountSID || !validTwilioSID(start.CallSID, "CA") {
		return twilioStreamMessage{}, nil, fmt.Errorf("invalid stream identity")
	}
	if !strings.EqualFold(start.MediaFormat.Encoding, "audio/x-mulaw") || start.MediaFormat.SampleRate != 8000 || start.MediaFormat.Channels != 1 {
		return twilioStreamMessage{}, nil, fmt.Errorf("unsupported Twilio media format")
	}
	nonce := strings.TrimSpace(start.CustomParameters["nonce"])
	session, ok := s.twilio.consumePending(nonce, start.AccountSID, start.CallSID)
	if !ok {
		return twilioStreamMessage{}, nil, fmt.Errorf("invalid or replayed search nonce")
	}
	return message, session, nil
}

func readTwilioMessage(ctx context.Context, connection *websocket.Conn) (twilioStreamMessage, error) {
	typeCode, raw, err := connection.Read(ctx)
	if err != nil {
		return twilioStreamMessage{}, err
	}
	if typeCode != websocket.MessageText {
		return twilioStreamMessage{}, fmt.Errorf("Twilio message must be text")
	}
	var message twilioStreamMessage
	if err := json.Unmarshal(raw, &message); err != nil {
		return twilioStreamMessage{}, err
	}
	return message, nil
}

func (connection *twilioMediaConnection) readLoop(ctx context.Context, initialSequence string) error {
	lastSequence, _ := strconv.ParseUint(initialSequence, 10, 64)
	malformed := 0
	for {
		message, err := readTwilioMessage(ctx, connection.ws)
		if err != nil {
			return err
		}
		sequence, err := strconv.ParseUint(message.SequenceNumber, 10, 64)
		if err != nil || sequence <= lastSequence {
			malformed++
			if malformed >= 3 {
				return fmt.Errorf("invalid Twilio message sequence")
			}
			continue
		}
		lastSequence = sequence
		switch message.Event {
		case "media":
			if !connection.handleInboundMedia(message) {
				malformed++
			}
		case "dtmf":
			if message.DTMF.Track == "inbound_track" && validDTMFDigit(message.DTMF.Digit) {
				pushDropOldest(connection.digits, message.DTMF.Digit)
			}
		case "mark":
			if name := strings.TrimSpace(message.Mark.Name); name != "" && len(name) <= 128 {
				pushDropOldest(connection.marks, name)
			}
		case "stop":
			return io.EOF
		default:
			malformed++
		}
		if malformed >= 3 {
			return fmt.Errorf("too many malformed Twilio messages")
		}
	}
}

func (connection *twilioMediaConnection) handleInboundMedia(message twilioStreamMessage) bool {
	if message.Media.Track != "inbound" || len(message.Media.Payload) > 48*1024 {
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(message.Media.Payload)
	if err != nil || len(raw) == 0 || len(raw) > 32*1024 {
		return false
	}
	timestampMS, err := strconv.ParseInt(message.Media.Timestamp, 10, 64)
	if err != nil || timestampMS < 0 {
		return false
	}
	samples := make([]int16, len(raw)*2)
	for index, value := range raw {
		sample := uLawToLinear(value)
		samples[index*2] = sample
		samples[index*2+1] = sample
	}
	frameAt := connection.startedAt.Add(time.Duration(timestampMS) * time.Millisecond)
	for offset := 0; offset < len(samples); offset += sipG722FrameSamples {
		end := minInt(offset+sipG722FrameSamples, len(samples))
		frame := pcmFrame{Samples: append([]int16(nil), samples[offset:end]...), At: frameAt.Add(time.Duration(offset) * time.Second / searchPCMRate)}
		pushDropOldest(connection.frames, frame)
	}
	return true
}

func pushDropOldest[T any](channel chan T, value T) {
	select {
	case channel <- value:
		return
	default:
	}
	select {
	case <-channel:
	default:
	}
	select {
	case channel <- value:
	default:
	}
}

func validDTMFDigit(digit string) bool {
	return len(digit) == 1 && strings.Contains("0123456789*#", digit)
}

// twilioLookupPort runs the unified location lookup over a Twilio Media Stream.
type twilioLookupPort struct {
	conn     *twilioMediaConnection
	language string
}

func (p twilioLookupPort) Prompt(ctx context.Context, menuID string, lineKey string, values map[string]string, onset <-chan time.Time) lookupInput {
	mark, err := p.conn.sendConfiguredPrompt(ctx, menuID, lineKey, values)
	if err != nil {
		return lookupInput{}
	}
	for {
		select {
		case <-ctx.Done():
			return lookupInput{}
		case at := <-onset:
			if !at.IsZero() {
				_ = p.conn.clear(ctx)
				return lookupInput{voice: true, onset: at}
			}
		case digit := <-p.conn.digits:
			if validDTMFDigit(digit) {
				_ = p.conn.clear(ctx)
				return lookupInput{digit: digit}
			}
		case played := <-p.conn.marks:
			if played == mark {
				return lookupInput{}
			}
		}
	}
}

func (p twilioLookupPort) Say(ctx context.Context, menuID string, lineKey string, values map[string]string) {
	_ = p.conn.playConfiguredPrompt(ctx, menuID, lineKey, values)
}

func (p twilioLookupPort) Ask(ctx context.Context, lineKey string, text string, timeout time.Duration) (string, bool) {
	return p.conn.playTextAndWaitDigit(ctx, lineKey, text, p.language, timeout)
}

func (p twilioLookupPort) Digits() <-chan string { return p.conn.digits }

func (p twilioLookupPort) StartVoice() <-chan pcmFrame {
	p.conn.drainFrames()
	return p.conn.frames
}

// StopVoice has nothing to release: inbound media keeps flowing into the
// bounded frame buffer, which StartVoice drains.
func (p twilioLookupPort) StopVoice() {}

func (connection *twilioMediaConnection) playConfiguredPrompt(ctx context.Context, menuID string, lineKey string, values map[string]string) error {
	mark, err := connection.sendConfiguredPrompt(ctx, menuID, lineKey, values)
	if err != nil {
		return err
	}
	return connection.waitMark(ctx, mark)
}

func (connection *twilioMediaConnection) sendConfiguredPrompt(ctx context.Context, menuID string, lineKey string, values map[string]string) (string, error) {
	if connection.promptPCMU != nil {
		raw, err := connection.promptPCMU(ctx, menuID, lineKey, values["lang"])
		if err != nil {
			return "", err
		}
		return connection.sendPCMU(ctx, raw)
	}
	values = connection.service.promptValues(values)
	audio, ok := connection.service.staticPromptAudio(menuID, lineKey, values)
	if !ok {
		var err error
		audio, err = connection.service.cache.GetPromptWithPolicy(ctx, menuID, lineKey, values, connection.service.defaultPlaybackPolicy(), false)
		if err != nil {
			return "", err
		}
	}
	raw, err := os.ReadFile(audio.PCMUPath)
	if err != nil {
		return "", err
	}
	return connection.sendPCMU(ctx, raw)
}

func (connection *twilioMediaConnection) playTextAndWaitDigit(ctx context.Context, lineKey string, text string, language string, timeout time.Duration) (string, bool) {
	var raw []byte
	var err error
	if connection.textPCMU != nil {
		raw, err = connection.textPCMU(ctx, lineKey, text, language)
	} else {
		var audio CachedAudio
		audio, err = connection.service.textPromptAudioForLanguage(ctx, lineKey, text, language)
		if err == nil {
			raw, err = os.ReadFile(audio.PCMUPath)
		}
	}
	if err != nil {
		return "", false
	}
	mark, err := connection.sendPCMU(ctx, raw)
	if err != nil {
		return "", false
	}
	// The response window starts after Twilio confirms prompt playback. Keep a
	// separate bounded playback deadline so longer ambiguity prompts are not
	// timed out while they are still queued at Twilio.
	timer := time.NewTimer(maxDuration(timeout, 30*time.Second))
	defer timer.Stop()
	played := false
	for {
		select {
		case <-ctx.Done():
			return "", false
		case digit := <-connection.digits:
			_ = connection.clear(ctx)
			return digit, true
		case name := <-connection.marks:
			if name == mark {
				played = true
				resetTimer(timer, timeout)
			}
		case <-timer.C:
			return "", played
		}
	}
}

func (connection *twilioMediaConnection) sendPCMU(ctx context.Context, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("prompt audio is empty")
	}
	markID, err := newSearchRequestID()
	if err != nil {
		return "", err
	}
	for offset := 0; offset < len(raw); offset += 3200 {
		end := minInt(offset+3200, len(raw))
		message := map[string]any{
			"event": "media", "streamSid": connection.streamSID,
			"media": map[string]string{"payload": base64.StdEncoding.EncodeToString(raw[offset:end])},
		}
		if err := connection.writeJSON(ctx, message); err != nil {
			return "", err
		}
	}
	if err := connection.writeJSON(ctx, map[string]any{
		"event": "mark", "streamSid": connection.streamSID, "mark": map[string]string{"name": markID},
	}); err != nil {
		return "", err
	}
	return markID, nil
}

func (connection *twilioMediaConnection) clear(ctx context.Context) error {
	return connection.writeJSON(ctx, map[string]any{"event": "clear", "streamSid": connection.streamSID})
}

func (connection *twilioMediaConnection) writeJSON(ctx context.Context, message map[string]any) error {
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	connection.writeMu.Lock()
	defer connection.writeMu.Unlock()
	return connection.ws.Write(writeCtx, websocket.MessageText, raw)
}

func (connection *twilioMediaConnection) waitMark(ctx context.Context, mark string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case current := <-connection.marks:
			if current == mark {
				return nil
			}
		}
	}
}

func (connection *twilioMediaConnection) drainFrames() {
	for {
		select {
		case <-connection.frames:
		default:
			return
		}
	}
}

func (s *Service) textPromptAudioForLanguage(ctx context.Context, lineKey string, text string, language string) (CachedAudio, error) {
	if s == nil || s.cache == nil {
		return CachedAudio{}, errors.New("IVR prompt cache is unavailable")
	}
	policy := s.staticPromptPolicy()
	policy.Language = fallbackText(language, policy.Language)
	return s.cache.GetTextPromptWithPolicy(ctx, "dynamic", safeID(lineKey), text, policy, false)
}
