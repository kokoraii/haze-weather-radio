package asr

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindSherpaModelPrefersInt8Networks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{
		"encoder.onnx", "encoder.int8.onnx", "decoder.int8.onnx",
		"joiner-epoch-99-avg-1.onnx", "tokens.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := findSherpaModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(paths.Encoder) != "encoder.int8.onnx" || filepath.Base(paths.Decoder) != "decoder.int8.onnx" ||
		filepath.Base(paths.Joiner) != "joiner-epoch-99-avg-1.onnx" || filepath.Base(paths.Tokens) != "tokens.txt" {
		t.Fatalf("model paths = %#v", paths)
	}
}

func TestFindSherpaModelNamesTheMissingFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := findSherpaModel(filepath.Join(dir, "absent")); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("missing directory error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "encoder.onnx"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := findSherpaModel(dir); err == nil || !strings.Contains(err.Error(), "decoder") {
		t.Fatalf("missing decoder error = %v", err)
	}
}

func TestReadPCM16WaveScalesSamples(t *testing.T) {
	t.Parallel()
	raw := make([]byte, 44+6)
	for index, sample := range []int16{0, 16384, -32768} {
		binary.LittleEndian.PutUint16(raw[44+index*2:], uint16(sample))
	}
	path := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	samples, err := readPCM16Wave(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 3 || samples[0] != 0 || samples[1] != 0.5 || samples[2] != -1 {
		t.Fatalf("samples = %v", samples)
	}
}
