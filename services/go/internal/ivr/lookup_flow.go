package ivr

import (
	"context"
	"time"
)

// lookupMenu holds the prompts of the unified location lookup.
const lookupMenu = "location_lookup"

// maxLookupKeys bounds keypad input; the longest spelled names stay well under it.
const maxLookupKeys = 32

// lookupInput is the first thing a caller did while a lookup prompt played.
type lookupInput struct {
	digit string
	onset time.Time
	voice bool
}

func (input lookupInput) empty() bool {
	return input.digit == "" && !input.voice
}

// lookupPort is how the unified lookup reaches a caller, over the SIP RTP edge
// or a Twilio Media Stream. The flow needs prompts, keypresses and caller audio.
type lookupPort interface {
	// Prompt plays a configured line and returns early with the first keypress
	// or, when onset is not nil, the moment the caller starts to speak.
	Prompt(ctx context.Context, menuID string, lineKey string, values map[string]string, onset <-chan time.Time) lookupInput
	// Say plays a configured line to the end, leaving keypresses queued.
	Say(ctx context.Context, menuID string, lineKey string, values map[string]string)
	// Ask plays generated text and waits up to timeout for one keypress.
	Ask(ctx context.Context, lineKey string, text string, timeout time.Duration) (string, bool)
	Digits() <-chan string
	// StartVoice discards stale caller audio and streams new frames until StopVoice.
	StartVoice() <-chan pcmFrame
	StopVoice()
}

type lookupOutcome uint8

const (
	lookupFound lookupOutcome = iota
	lookupGeophysical
	lookupNoInput   // the caller went silent
	lookupExhausted // every attempt ended without a location
)

type lookupAttemptResult uint8

const (
	lookupHeard lookupAttemptResult = iota
	lookupSilent
	lookupVoiceFailed
)

// lookupRequest starts a lookup. Selector is the province or region of a
// regional line, empty for nationwide lines.
type lookupRequest struct {
	Language       string
	Selector       string
	CallerProvince string
}

// runLocationLookup prompts until the caller names a location, asks for the
// geophysical alert, goes silent, or runs out of attempts. Picking a province
// narrows the next prompt without using up an attempt.
func (s *Service) runLocationLookup(ctx context.Context, port lookupPort, request lookupRequest) (ResolvedLocation, lookupOutcome) {
	menu, _ := s.cfg.Prompts.Menu(lookupMenu)
	lookup := locationLookup{codes: s.lookupCodes(), index: s.searchIndex}
	voice := s.cfg.IVR.Search.voiceEnabled()
	selector := request.Selector
	values := map[string]string{"lang": request.Language}
	for attempt := 0; attempt < maxInt(1, menu.Retries+1) && ctx.Err() == nil; {
		scope := newLookupScope(request.Language, selector, request.CallerProvince, s.cfg.IVR.Search.CallerHintEnabled)
		decision, heard := s.lookupAttempt(ctx, port, lookup, scope, voice, menu.Timeout)
		switch heard {
		case lookupSilent:
			return ResolvedLocation{}, lookupNoInput
		case lookupVoiceFailed:
			port.Say(ctx, lookupMenu, "voice_unavailable", values)
			voice = false
			continue
		}
		switch decision.Kind {
		case locationLookupGeophysical:
			return ResolvedLocation{}, lookupGeophysical
		case locationLookupRegion:
			selector = decision.Selector
			continue
		}
		if location, ok := s.confirmLookup(ctx, port, request.Language, decision); ok {
			return location, lookupFound
		}
		if decision.Kind == locationSearchNoMatch {
			port.Say(ctx, lookupMenu, "no_match", values)
		}
		attempt++
	}
	return ResolvedLocation{}, lookupExhausted
}

// lookupAttempt plays one prompt while listening for keys and speech at once.
// The first keypress stops voice capture; speech onset hands the utterance to
// ASR through the broker.
func (s *Service) lookupAttempt(ctx context.Context, port lookupPort, lookup locationLookup, scope lookupScope, voice bool, timeout time.Duration) (locationSearchDecision, lookupAttemptResult) {
	language := scope.Search.Language
	values := map[string]string{"lang": language, "region": lookupRegionName(language, scope.Selector)}
	captureCtx, stopCapture := context.WithCancel(ctx)
	defer stopCapture()
	var capture voiceCapture
	if voice {
		capture = startAdaptiveVoiceCapture(captureCtx, port.StartVoice(), s.cfg.IVR.Search)
		defer port.StopVoice()
	}
	input := port.Prompt(ctx, lookupMenu, lookupPromptLine(scope.Selector != "", voice), values, capture.Onset)
	if input.empty() {
		input = waitLookupInput(ctx, port.Digits(), capture.Onset, timeout)
	}
	noMatch := locationSearchDecision{Kind: locationSearchNoMatch}
	switch {
	case input.voice:
		s.metrics.SearchVoice.Add(1)
		captured, ok := waitCapturedVoice(ctx, capture.Done)
		if !ok {
			return noMatch, lookupVoiceFailed
		}
		result, err := s.transcribeSearchAudio(ctx, captured, language, scope.Search.Region)
		if err != nil {
			s.metrics.ASRFailures.Add(1)
			if asrHeardNothing(result.Code) {
				return noMatch, lookupHeard
			}
			return noMatch, lookupVoiceFailed
		}
		return lookup.Spoken(result.Text, scope), lookupHeard
	case input.digit != "":
		stopCapture()
		if voice {
			port.StopVoice()
		}
		keys := s.collectLookupKeys(ctx, port.Digits(), input.digit, scope)
		decision := lookup.Keypad(keys, scope, s.cfg.IVR.Search.MultitapWindow)
		s.countKeypadLookup(decision)
		return decision, lookupHeard
	}
	return noMatch, lookupSilent
}

// asrHeardNothing separates "the recognizer found no words" from the
// recognizer itself being unavailable, which switches the call to keypad only.
func asrHeardNothing(code string) bool {
	return code == "provider_error" || code == "invalid_request"
}

func lookupPromptLine(regional bool, voice bool) string {
	switch {
	case regional && voice:
		return "main_region"
	case regional:
		return "main_region_keypad"
	case voice:
		return "main"
	default:
		return "main_keypad"
	}
}

func (s *Service) lookupCodes() lookupCodes {
	if s.resolver != nil {
		return s.resolver
	}
	return NewResolver(s.cfg)
}

func (s *Service) countKeypadLookup(decision locationSearchDecision) {
	if len(decision.Matches) == 0 {
		return
	}
	switch decision.Matches[0].Method {
	case locationSearchT9:
		s.metrics.SearchT9.Add(1)
	case locationSearchMultitap:
		s.metrics.SearchMultitap.Add(1)
	}
}

// waitLookupInput waits after the prompt for the caller's first keypress or
// speech onset.
func waitLookupInput(ctx context.Context, digits <-chan string, onset <-chan time.Time, timeout time.Duration) lookupInput {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return lookupInput{}
		case at := <-onset:
			if !at.IsZero() {
				return lookupInput{onset: at, voice: true}
			}
		case digit := <-digits:
			if validDTMFDigit(digit) {
				return lookupInput{digit: digit}
			}
		case <-timer.C:
			return lookupInput{}
		}
	}
}

// collectLookupKeys gathers keypad input after the first key until pound, an
// idle pause, or an early auto-submit once the digits already form a valid
// location code. Star erases the last key.
func (s *Service) collectLookupKeys(ctx context.Context, digits <-chan string, first string, scope lookupScope) []lookupKey {
	keys := make([]lookupKey, 0, 16)
	idle := time.NewTimer(s.cfg.IVR.Search.IdleSubmit)
	defer idle.Stop()
	var submitTimer *time.Timer
	var submit <-chan time.Time
	defer func() {
		if submitTimer != nil {
			submitTimer.Stop()
		}
	}()
	feed := func(digit string) bool {
		switch {
		case digit == "#":
			return true
		case digit == "*":
			if len(keys) > 0 {
				keys = keys[:len(keys)-1]
			}
		case len(digit) == 1 && digit[0] >= '0' && digit[0] <= '9':
			keys = append(keys, lookupKey{Digit: digit[0], At: time.Now()})
			if len(keys) >= maxLookupKeys {
				return true
			}
		default:
			return false
		}
		resetTimer(idle, s.cfg.IVR.Search.IdleSubmit)
		if submitTimer != nil {
			submitTimer.Stop()
			submitTimer, submit = nil, nil
		}
		if delay, ok := s.lookupAutoSubmitDelay(lookupDigits(keys), scope); ok {
			submitTimer = time.NewTimer(delay)
			submit = submitTimer.C
		}
		return false
	}
	if feed(first) {
		return keys
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case digit := <-digits:
			if feed(digit) {
				return keys
			}
		case <-submit:
			return keys
		case <-idle.C:
			return keys
		}
	}
}

// lookupAutoSubmitDelay reports how long to wait before acting on digits that
// already name something, so callers who know their code need not press pound.
func (s *Service) lookupAutoSubmitDelay(digits string, scope lookupScope) (time.Duration, bool) {
	if digits == "" {
		return 0, false
	}
	if digits == "0" && scope.Selector == "" {
		return sipLocationAutoSubmitDelay, true
	}
	if scope.Selector != "" {
		if code, ok := s.lookupCodes().helloWeatherCodeForProvinceNumber(scope.Selector, digits); ok {
			if delay, valid := s.locationCodeAutoSubmitDelay(digits, code); valid {
				return delay, true
			}
		}
	}
	return s.locationCodeAutoSubmitDelay(digits, digits)
}

func (s *Service) locationCodeCurrentlyValid(code string) bool {
	if s.resolver != nil {
		return s.resolver.CanAutoSubmitCallerCode(code)
	}
	_, err := s.resolveLocation(code)
	return err == nil
}

func (s *Service) locationCodeAutoSubmitDelay(typedCode string, resolvedCode string) (time.Duration, bool) {
	if !s.locationCodeCurrentlyValid(resolvedCode) {
		return 0, false
	}
	if s.resolver != nil && s.resolver.IsFullHelloWeatherCode(typedCode) {
		return sipFullHelloAutoSubmitDelay, true
	}
	return sipLocationAutoSubmitDelay, true
}

// confirmLookup turns a decision into a location, asking the caller when the
// match is not certain. Choices are read one at a time.
func (s *Service) confirmLookup(ctx context.Context, port lookupPort, language string, decision locationSearchDecision) (ResolvedLocation, bool) {
	switch decision.Kind {
	case locationSearchAccept:
		s.metrics.SearchAccepted.Add(1)
		return localizedSearchLocation(decision.Matches[0], language), true
	case locationSearchConfirm:
		s.metrics.SearchConfirmations.Add(1)
		match := decision.Matches[0]
		text := localizedConfirmPrompt(language, match.DisplayName, match.Target.Location.Province)
		if digit, ok := port.Ask(ctx, "location_search_confirm", text, 8*time.Second); ok && digit == "1" {
			s.metrics.SearchAccepted.Add(1)
			return localizedSearchLocation(match, language), true
		}
	case locationSearchChoices:
		s.metrics.SearchAmbiguities.Add(1)
		current := 0
		for ctx.Err() == nil && len(decision.Matches) > 0 {
			digit, ok := port.Ask(ctx, "location_search_choices", localizedAmbiguityPrompt(language, decision.Matches[current]), 10*time.Second)
			if !ok {
				return ResolvedLocation{}, false
			}
			var action locationSearchChoiceAction
			current, action = advanceLocationSearchChoice(current, len(decision.Matches), digit)
			switch action {
			case locationSearchChoiceBack:
				return ResolvedLocation{}, false
			case locationSearchChoiceAccept:
				s.metrics.SearchAccepted.Add(1)
				return localizedSearchLocation(decision.Matches[current], language), true
			}
		}
	default:
		s.metrics.SearchNoMatch.Add(1)
	}
	return ResolvedLocation{}, false
}
