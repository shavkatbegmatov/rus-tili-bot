package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const maxTTSRunes = 300

// TTSCache stores synthesized WAV audio on disk and deduplicates concurrent requests per phrase.
type TTSCache struct {
	dir    string
	client *Client

	mu       sync.Mutex
	inFlight map[string]*inflightCall
}

type inflightCall struct {
	done chan struct{}
	data []byte
	err  error
}

// NewTTSCache creates <dataDir>/tts_cache and returns a thread-safe TTS cache.
func NewTTSCache(dataDir string, client *Client) (*TTSCache, error) {
	dir := filepath.Join(dataDir, "tts_cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create tts_cache dir: %w", err)
	}
	return &TTSCache{
		dir:      dir,
		client:   client,
		inFlight: make(map[string]*inflightCall),
	}, nil
}

// IsEnabled reports whether Gemini TTS synthesis is available.
func (tc *TTSCache) IsEnabled() bool {
	return tc != nil && tc.client != nil && tc.client.IsEnabled()
}

// GetOrSynthesize returns cached WAV audio for text or synthesizes and persists it once.
func (tc *TTSCache) GetOrSynthesize(ctx context.Context, text string) ([]byte, error) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil, errors.New("text is required")
	}
	if utf8.RuneCountInString(clean) > maxTTSRunes {
		clean = string([]rune(clean)[:maxTTSRunes])
	}

	key := cacheKey(clean, tc.modelName(), tc.voiceName())
	cachePath := filepath.Join(tc.dir, key+".wav")

	if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 44 {
		return cached, nil
	}

	if !tc.IsEnabled() {
		return nil, ErrDisabled
	}

	tc.mu.Lock()
	if call, ok := tc.inFlight[key]; ok {
		tc.mu.Unlock()
		select {
		case <-call.done:
			return call.data, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &inflightCall{done: make(chan struct{})}
	tc.inFlight[key] = call
	tc.mu.Unlock()

	wav, err := tc.client.SynthesizeSpeech(ctx, clean)
	if err == nil && len(wav) > 44 {
		tmpPath := cachePath + ".tmp"
		if wErr := os.WriteFile(tmpPath, wav, 0o644); wErr == nil {
			_ = os.Rename(tmpPath, cachePath)
		}
	}

	call.data = wav
	call.err = err
	close(call.done)

	tc.mu.Lock()
	delete(tc.inFlight, key)
	tc.mu.Unlock()

	return wav, err
}

func (tc *TTSCache) modelName() string {
	if tc.client == nil || tc.client.ttsModel == "" {
		return "gemini-3.8-flash-tts"
	}
	return tc.client.ttsModel
}

func (tc *TTSCache) voiceName() string {
	if tc.client == nil {
		return "Kore"
	}
	return tc.client.ttsVoice
}

func cacheKey(text, model, voice string) string {
	sum := sha256.Sum256([]byte(model + "|" + voice + "|" + text))
	return hex.EncodeToString(sum[:])
}
