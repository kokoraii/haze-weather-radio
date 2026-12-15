package asr

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// sherpaModelPaths are the files of a sherpa-onnx transducer model directory,
// such as an extracted Parakeet TDT or Zipformer release archive.
type sherpaModelPaths struct {
	Encoder string
	Decoder string
	Joiner  string
	Tokens  string
}

// findSherpaModel locates encoder, decoder and joiner networks and tokens.txt
// in dir. Release archives name the networks differently ("encoder.int8.onnx",
// "encoder-epoch-99-avg-1.onnx"), so each is matched by prefix, preferring
// int8 builds when both precisions ship.
func findSherpaModel(dir string) (sherpaModelPaths, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return sherpaModelPaths{}, fmt.Errorf("sherpa-onnx model directory %q is not installed", dir)
	}
	find := func(part string) (string, error) {
		matches, _ := filepath.Glob(filepath.Join(dir, part+"*.onnx"))
		if len(matches) == 0 {
			return "", fmt.Errorf("sherpa-onnx model directory %q has no %s network", dir, part)
		}
		sort.SliceStable(matches, func(left, right int) bool {
			return strings.Contains(filepath.Base(matches[left]), ".int8.") && !strings.Contains(filepath.Base(matches[right]), ".int8.")
		})
		return matches[0], nil
	}
	var paths sherpaModelPaths
	if paths.Encoder, err = find("encoder"); err != nil {
		return sherpaModelPaths{}, err
	}
	if paths.Decoder, err = find("decoder"); err != nil {
		return sherpaModelPaths{}, err
	}
	if paths.Joiner, err = find("joiner"); err != nil {
		return sherpaModelPaths{}, err
	}
	paths.Tokens = filepath.Join(dir, "tokens.txt")
	if _, err := os.Stat(paths.Tokens); err != nil {
		return sherpaModelPaths{}, fmt.Errorf("sherpa-onnx model directory %q has no tokens.txt", dir)
	}
	return paths, nil
}

// readPCM16Wave decodes the IVR's canonical mono PCM16 spool WAV, already
// checked by validateWaveFile, into the [-1, 1] samples sherpa-onnx expects.
func readPCM16Wave(path string) ([]float32, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) <= 44 {
		return nil, fmt.Errorf("WAV has no audio")
	}
	pcm := raw[44:]
	samples := make([]float32, len(pcm)/2)
	for index := range samples {
		samples[index] = float32(int16(binary.LittleEndian.Uint16(pcm[index*2:]))) / 32768
	}
	return samples, nil
}
