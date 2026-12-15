//go:build cgo && ((windows && (amd64 || 386)) || (darwin && (amd64 || arm64)) || (linux && (amd64 || arm64 || arm || 386 || mips || mips64 || mips64le || mipsle)))

package asr

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Run against an installed model with, for example:
// HAZE_TEST_SHERPA_MODEL_DIR=runtime/models/asr/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8
// HAZE_TEST_SHERPA_AUDIO=<mono 16 kHz PCM16 WAV with a 44-byte header>
// On Windows, build the test binary with go test -c and put sherpa-onnx's DLLs
// beside it, as the bundle does: System32 ships an older onnxruntime.dll that
// otherwise loads first and crashes the recognizer.
func TestSherpaTranscriberIntegration(t *testing.T) {
	modelDir := strings.TrimSpace(os.Getenv("HAZE_TEST_SHERPA_MODEL_DIR"))
	audioPath := strings.TrimSpace(os.Getenv("HAZE_TEST_SHERPA_AUDIO"))
	if modelDir == "" || audioPath == "" {
		t.Skip("set HAZE_TEST_SHERPA_MODEL_DIR and HAZE_TEST_SHERPA_AUDIO")
	}
	transcriber, err := newSherpaTranscriber(Config{ModelDir: modelDir, ModelType: defaultSherpaModelType, RuntimeThreads: 4})
	if err != nil {
		t.Fatalf("load sherpa-onnx model: %v", err)
	}
	defer transcriber.Close()
	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
	defer cancel()
	started := time.Now()
	text, err := transcriber.Transcribe(ctx, audioPath, "en", "")
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if text == "" {
		t.Fatal("sherpa-onnx returned an empty transcript")
	}
	t.Logf("transcript %q in %s", text, time.Since(started))
}
