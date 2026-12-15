//go:build !cgo || (!windows && !darwin && !linux) || (windows && !amd64 && !386) || (darwin && !amd64 && !arm64) || (linux && !amd64 && !arm64 && !arm && !386 && !mips && !mips64 && !mips64le && !mipsle)

package asr

import (
	"context"
	"errors"
)

// sherpaTranscriber is absent from builds without the native sherpa-onnx
// binding (FreeBSD, or CGO disabled). ASR then runs degraded, keypad only,
// unless local_whisper is configured instead.
type sherpaTranscriber struct{}

func newSherpaTranscriber(Config) (*sherpaTranscriber, error) {
	return nil, errors.New("this build has no native sherpa-onnx runtime; set services.go.asr.provider to local_whisper")
}

func (t *sherpaTranscriber) Transcribe(context.Context, string, string, string) (string, error) {
	return "", &providerFailure{code: "provider_unavailable"}
}

func (t *sherpaTranscriber) Close() {}
