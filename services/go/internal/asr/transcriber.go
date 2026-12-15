package asr

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Transcriber is the provider boundary used by the bounded worker pool.
type Transcriber interface {
	Transcribe(ctx context.Context, audioPath string, language string, prompt string) (string, error)
}

// runtimeTranscriber is a provider that owns native or process resources.
type runtimeTranscriber interface {
	Transcriber
	Close()
}

// newRuntimeTranscriber starts the configured local provider: sherpa-onnx in
// process, or the whisper-server sidecar.
func newRuntimeTranscriber(ctx context.Context, cfg Config) (runtimeTranscriber, error) {
	if cfg.Provider == providerLocalWhisper {
		whisper, err := newLocalWhisperTranscriber(ctx, cfg)
		if err != nil {
			return nil, err
		}
		return whisper, nil
	}
	sherpa, err := newSherpaTranscriber(cfg)
	if err != nil {
		return nil, err
	}
	return sherpa, nil
}

type providerFailure struct {
	code           string
	retryable      bool
	restartRuntime bool
	cause          error
}

func (e *providerFailure) Error() string {
	if e.cause == nil {
		return fmt.Sprintf("ASR provider failure: %s", e.code)
	}
	return fmt.Sprintf("ASR provider failure: %s: %v", e.code, e.cause)
}

func (e *providerFailure) Unwrap() error {
	return e.cause
}

func classifyProviderError(err error) (string, bool) {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout", true
	}
	var failure *providerFailure
	if errors.As(err, &failure) {
		return failure.code, failure.retryable
	}
	return "provider_error", false
}

func primaryLanguage(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "" {
		return ""
	}
	if index := strings.IndexAny(language, "-_"); index > 0 {
		language = language[:index]
	}
	if len(language) != 2 {
		return ""
	}
	return language
}
