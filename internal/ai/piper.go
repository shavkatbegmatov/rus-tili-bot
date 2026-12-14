package ai

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LocalSynthesizer generates WAV audio locally as a zero-cost fallback when cloud TTS is unavailable or rate-limited.
type LocalSynthesizer interface {
	IsEnabled() bool
	SynthesizeWAV(ctx context.Context, text string) ([]byte, error)
}

// PiperTTS runs the open-source Piper neural TTS binary on demand (0 MB idle RAM).
type PiperTTS struct {
	binPath   string
	modelPath string
	sem       chan struct{}
}

// NewPiperTTS checks whether binPath and modelPath exist on disk and returns a serialized PiperTTS engine.
func NewPiperTTS(binPath, modelPath string) *PiperTTS {
	bin := strings.TrimSpace(binPath)
	mdl := strings.TrimSpace(modelPath)
	if bin == "" || mdl == "" {
		return &PiperTTS{}
	}
	if _, err := os.Stat(bin); err != nil {
		return &PiperTTS{}
	}
	if _, err := os.Stat(mdl); err != nil {
		return &PiperTTS{}
	}
	return &PiperTTS{
		binPath:   bin,
		modelPath: mdl,
		sem:       make(chan struct{}, 1),
	}
}

// IsEnabled reports whether both the Piper binary and voice model exist.
func (p *PiperTTS) IsEnabled() bool {
	return p != nil && p.binPath != "" && p.modelPath != ""
}

// SynthesizeWAV generates WAV bytes for text using Piper (one process at a time).
func (p *PiperTTS) SynthesizeWAV(ctx context.Context, text string) ([]byte, error) {
	if !p.IsEnabled() {
		return nil, errors.New("piper tts is not installed")
	}
	clean := strings.TrimSpace(stripStressMarks(text))
	if clean == "" {
		return nil, errors.New("empty text for piper tts")
	}

	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	tmpFile, err := os.CreateTemp("", "piper-*.wav")
	if err != nil {
		return nil, fmt.Errorf("create temp wav: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, p.binPath, "--model", p.modelPath, "--output_file", tmpPath)
	cmd.Dir = filepath.Dir(p.binPath)
	cmd.Stdin = strings.NewReader(clean + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("piper exec failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	wav, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("read piper wav: %w", err)
	}
	if len(wav) <= 44 || !bytes.Equal(wav[0:4], []byte("RIFF")) {
		return nil, errors.New("piper produced invalid wav output")
	}
	return wav, nil
}

func stripStressMarks(s string) string {
	return strings.ReplaceAll(s, "\u0301", "")
}
