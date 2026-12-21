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
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxTTSRunes          = 300
	geminiQuotaCooldown  = 15 * time.Minute
	defaultCacheMaxBytes = 512 << 20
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

	// sizeMu guards disk usage accounting; beyond maxBytes the least recently used files are evicted.
	sizeMu    sync.Mutex
	sizeBytes int64
	maxBytes  int64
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
	tc := &TTSCache{
		dir:      dir,
		client:   client,
		inFlight: make(map[string]*inflightCall),
		maxBytes: defaultCacheMaxBytes,
	}
	for _, f := range tc.cacheFiles() {
		tc.sizeBytes += f.size
	}
	return tc, nil
}

// SetMaxBytes sets the disk cache size limit (default 512 MiB) and evicts immediately if it is exceeded.
func (tc *TTSCache) SetMaxBytes(n int64) {
	if tc == nil || n <= 0 {
		return
	}
	tc.sizeMu.Lock()
	defer tc.sizeMu.Unlock()
	tc.maxBytes = n
	tc.evictLocked()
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

// Stats returns the number of cached audio files and their total size in bytes.
func (tc *TTSCache) Stats() (files int, bytes int64) {
	if tc == nil {
		return 0, 0
	}
	list := tc.cacheFiles()
	for _, f := range list {
		bytes += f.size
	}
	return len(list), bytes
}

// WarmupLocal pre-generates cached WAV files using only the free local synthesizer (never Gemini TTS).
func (tc *TTSCache) WarmupLocal(ctx context.Context, phrases []string, logger *slog.Logger) {
	if tc == nil || tc.local == nil || !tc.local.IsEnabled() || len(phrases) == 0 {
		return
	}
	const maxWarm = 60
	warmed := 0
	for _, raw := range phrases {
		if ctx.Err() != nil || warmed >= maxWarm {
			break
		}
		clean := strings.TrimSpace(raw)
		if clean == "" || utf8.RuneCountInString(clean) > maxTTSRunes {
			continue
		}
		localPath := filepath.Join(tc.dir, "local_"+cacheKey(clean, "piper", "ru")+".wav")
		if _, ok := tc.readCached(localPath); ok {
			continue
		}
		wav, err := tc.local.SynthesizeWAV(ctx, clean)
		if err == nil && len(wav) > 44 {
			tc.writeCache(localPath, wav)
			warmed++
		}
		t := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
	if warmed > 0 && logger != nil {
		logger.Info("local tts cache warmed up", "files", warmed)
	}
}

// GetOrSynthesizeDialogue synthesizes each dialogue line and caches one continuous WAV with pauses.
func (tc *TTSCache) GetOrSynthesizeDialogue(ctx context.Context, cacheID string, lines []string) ([]byte, error) {
	if len(lines) == 0 {
		return nil, errors.New("dialogue lines required")
	}
	key := cacheKey(cacheID+":"+strings.Join(lines, "|"), tc.modelName(), tc.voiceName())
	cachePath := filepath.Join(tc.dir, "dlg_"+key+".wav")
	if cached, ok := tc.readCached(cachePath); ok {
		return cached, nil
	}
	clips := make([][]byte, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		wav, err := tc.GetOrSynthesize(ctx, ln)
		if err != nil {
			return nil, err
		}
		clips = append(clips, wav)
	}
	merged, err := ConcatWAVs(clips, 350)
	if err != nil {
		return nil, err
	}
	tc.writeCache(cachePath, merged)
	return merged, nil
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

	if cached, ok := tc.readCached(cachePath); ok {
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
			tc.writeCache(cachePath, wav)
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
		if cached, ok := tc.readCached(localPath); ok {
			return cached, nil
		}
		wav, err := tc.local.SynthesizeWAV(ctx, clean)
		if err == nil && len(wav) > 44 {
			tc.writeCache(localPath, wav)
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

// readCached returns a cached WAV and refreshes its mtime, which eviction uses as "last used".
func (tc *TTSCache) readCached(path string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) <= 44 {
		return nil, false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return data, true
}

// writeCache stores wav atomically (temp file + rename) and enforces the size limit.
func (tc *TTSCache) writeCache(path string, wav []byte) {
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, wav, 0o644); err != nil {
		return
	}

	tc.sizeMu.Lock()
	defer tc.sizeMu.Unlock()
	var oldSize int64
	if info, err := os.Stat(path); err == nil {
		oldSize = info.Size()
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	tc.sizeBytes += int64(len(wav)) - oldSize
	tc.evictLocked()
}

type cacheFile struct {
	path    string
	size    int64
	modTime time.Time
}

func (tc *TTSCache) cacheFiles() []cacheFile {
	entries, err := os.ReadDir(tc.dir)
	if err != nil {
		return nil
	}
	files := make([]cacheFile, 0, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".wav") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, cacheFile{path: filepath.Join(tc.dir, e.Name()), size: info.Size(), modTime: info.ModTime()})
	}
	return files
}

// evictLocked removes least recently used files down to 90% of maxBytes once the limit is exceeded.
// Callers must hold sizeMu.
func (tc *TTSCache) evictLocked() {
	if tc.sizeBytes <= tc.maxBytes {
		return
	}
	files := tc.cacheFiles()
	var total int64
	for _, f := range files {
		total += f.size
	}
	tc.sizeBytes = total // resync with what is actually on disk
	if total <= tc.maxBytes {
		return
	}

	sort.Slice(files, func(i, j int) bool { return files[i].modTime.Before(files[j].modTime) })
	target := tc.maxBytes / 10 * 9
	removed := 0
	for _, f := range files {
		if tc.sizeBytes <= target {
			break
		}
		if err := os.Remove(f.path); err == nil {
			tc.sizeBytes -= f.size
			removed++
		}
	}
	slog.Info("tts cache evicted old files", "removed", removed, "size_bytes", tc.sizeBytes, "max_bytes", tc.maxBytes)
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
