package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxTTSRunes          = 300
	geminiQuotaCooldown  = 15 * time.Minute
)

// TTSCache stores synthesized WAV audio on disk and deduplicates concurrent requests per phrase.
type TTSCache struct {
	dir    string
	client *Client
	local  LocalSynthesizer

	cooldownMu          sync.Mutex
	geminiCooldownUntil time.Time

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

// SetLocalFallback configures a local zero-cost synthesizer (e.g., Piper) used when Gemini TTS is disabled, cooled down, or errors.
func (tc *TTSCache) SetLocalFallback(local LocalSynthesizer) {
	if tc == nil {
		return
	}
	tc.local = local
}

// IsEnabled reports whether either Gemini TTS or local fallback TTS synthesis is available.
func (tc *TTSCache) IsEnabled() bool {
	if tc == nil {
		return false
	}
	return (tc.client != nil && tc.client.IsEnabled()) || (tc.local != nil && tc.local.IsEnabled())
}

// GetOrSynthesize returns cached WAV audio for text or synthesizes via Gemini TTS (with fallback to local Piper) and persists it.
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

	wav, err := tc.synthesizeAndCache(ctx, clean, key, cachePath)

	call.data = wav
	call.err = err
	close(call.done)

	tc.mu.Lock()
	delete(tc.inFlight, key)
	tc.mu.Unlock()

	return wav, err
}

func (tc *TTSCache) synthesizeAndCache(ctx context.Context, clean, key, cachePath string) ([]byte, error) {
	var geminiErr error
	if tc.client != nil && tc.client.IsEnabled() && !tc.inCooldown() {
		wav, err := tc.client.SynthesizeSpeech(ctx, clean)
		if err == nil && len(wav) > 44 {
			writeCacheAtomic(cachePath, wav)
			return wav, nil
		}
		geminiErr = err
		if IsQuotaErr(err) {
			tc.setCooldown(geminiQuotaCooldown)
			slog.Warn("gemini tts quota exhausted, switching to local fallback", "cooldown_min", int(geminiQuotaCooldown.Minutes()))
		} else if err != nil {
			slog.Warn("gemini tts unavailable, checking local fallback", "err", err)
		}
	}

	if tc.local != nil && tc.local.IsEnabled() {
		localPath := filepath.Join(tc.dir, "local_"+cacheKey(clean, "piper", "ru")+".wav")
		if cached, err := os.ReadFile(localPath); err == nil && len(cached) > 44 {
			return cached, nil
		}
		wav, err := tc.local.SynthesizeWAV(ctx, clean)
		if err == nil && len(wav) > 44 {
			writeCacheAtomic(localPath, wav)
			return wav, nil
		}
		if err != nil {
			slog.Warn("local piper tts failed", "err", err)
			if geminiErr != nil {
				return nil, geminiErr
			}
			return nil, err
		}
	}

	if geminiErr != nil {
		return nil, geminiErr
	}
	return nil, ErrDisabled
}

func (tc *TTSCache) inCooldown() bool {
	tc.cooldownMu.Lock()
	defer tc.cooldownMu.Unlock()
	return time.Now().Before(tc.geminiCooldownUntil)
}

func (tc *TTSCache) setCooldown(d time.Duration) {
	tc.cooldownMu.Lock()
	tc.geminiCooldownUntil = time.Now().Add(d)
	tc.cooldownMu.Unlock()
}

func writeCacheAtomic(path string, wav []byte) {
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, wav, 0o644); err == nil {
		_ = os.Rename(tmpPath, path)
	}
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
