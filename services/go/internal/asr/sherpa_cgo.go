//go:build cgo && ((windows && (amd64 || 386)) || (darwin && (amd64 || arm64)) || (linux && (amd64 || arm64 || arm || 386 || mips || mips64 || mips64le || mipsle)))

package asr

import (
	"context"
	"fmt"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/sherpa_onnx"
)

// sherpaTranscriber recognizes speech in-process with a sherpa-onnx offline
// transducer, by default NVIDIA Parakeet TDT v3, which covers English, French
// and Spanish in one model. Unlike Whisper it decodes only the audio it is
// given, needs no subprocess or HTTP hop, and does not invent text on silence.
type sherpaTranscriber struct {
	// mu serializes decoding: one decode already spreads over RuntimeThreads
	// cores, and the worker queue in front of it stays bounded.
	mu         sync.Mutex
	recognizer *sherpa.OfflineRecognizer
}

func newSherpaTranscriber(cfg Config) (*sherpaTranscriber, error) {
	paths, err := findSherpaModel(cfg.ModelDir)
	if err != nil {
		return nil, err
	}
	config := sherpa.OfflineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{SampleRate: 16000, FeatureDim: 80},
		ModelConfig: sherpa.OfflineModelConfig{
			Transducer: sherpa.OfflineTransducerModelConfig{
				Encoder: paths.Encoder,
				Decoder: paths.Decoder,
				Joiner:  paths.Joiner,
			},
			Tokens:     paths.Tokens,
			NumThreads: cfg.RuntimeThreads,
			Provider:   "cpu",
			ModelType:  cfg.ModelType,
		},
		DecodingMethod: "greedy_search",
	}
	recognizer := sherpa.NewOfflineRecognizer(&config)
	if recognizer == nil {
		return nil, fmt.Errorf("sherpa-onnx could not load the %s model in %q", cfg.ModelType, cfg.ModelDir)
	}
	return &sherpaTranscriber{recognizer: recognizer}, nil
}

// Transcribe decodes one utterance. The language and prompt hints are unused:
// Parakeet detects the language itself and takes no text prompt.
func (t *sherpaTranscriber) Transcribe(ctx context.Context, audioPath string, _ string, _ string) (string, error) {
	samples, err := readPCM16Wave(audioPath)
	if err != nil {
		return "", &providerFailure{code: "invalid_request", cause: err}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	stream := sherpa.NewOfflineStream(t.recognizer)
	defer sherpa.DeleteOfflineStream(stream)
	stream.AcceptWaveform(16000, samples)
	t.recognizer.Decode(stream)
	result := stream.GetResult()
	if result == nil {
		return "", nil
	}
	return strings.TrimSpace(result.Text), nil
}

func (t *sherpaTranscriber) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.recognizer != nil {
		sherpa.DeleteOfflineRecognizer(t.recognizer)
		t.recognizer = nil
	}
}
