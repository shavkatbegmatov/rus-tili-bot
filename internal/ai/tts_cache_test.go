package ai

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSynth returns a fixed-size WAV-looking payload so cache accounting is predictable.
type fakeSynth struct{ size int }

func (f fakeSynth) IsEnabled() bool { return true }

func (f fakeSynth) SynthesizeWAV(_ context.Context, text string) ([]byte, error) {
	wav := make([]byte, f.size)
	copy(wav, "RIFF")
	return wav, nil
}

func cacheDirSize(t *testing.T, dir string) (int64, int) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	var total int64
	count := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".wav") {
			continue
		}
		info, _ := e.Info()
		total += info.Size()
		count++
	}
	return total, count
}

func TestTTSCacheEvictsLeastRecentlyUsed(t *testing.T) {
	dataDir := t.TempDir()
	tc, err := NewTTSCache(dataDir, NewClient("", "", "", ""))
	if err != nil {
		t.Fatalf("NewTTSCache: %v", err)
	}
	tc.SetLocalFallback(fakeSynth{size: 1000})
	tc.SetMaxBytes(3500) // room for 3 files; eviction trims to 90% (3150) => 3 files

	ctx := t.Context()
	for i := 0; i < 3; i++ {
		if _, err := tc.GetOrSynthesize(ctx, fmt.Sprintf("фраза %d", i)); err != nil {
			t.Fatalf("synthesize %d: %v", i, err)
		}
	}
	// Make "фраза 0" the most recently used, so "фраза 1" is the oldest.
	dir := filepath.Join(dataDir, "tts_cache")
	old := time.Now().Add(-time.Hour)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		_ = os.Chtimes(filepath.Join(dir, e.Name()), old, old)
	}
	if _, err := tc.GetOrSynthesize(ctx, "фраза 0"); err != nil {
		t.Fatalf("cache hit: %v", err)
	}

	if _, err := tc.GetOrSynthesize(ctx, "фраза 3"); err != nil {
		t.Fatalf("synthesize 3: %v", err)
	}
	total, count := cacheDirSize(t, dir)
	if total > 3500 || count != 3 {
		t.Fatalf("expected cache trimmed to 3 files <= 3500 bytes, got %d files / %d bytes", count, total)
	}
	recent := filepath.Join(dir, "local_"+cacheKey("фраза 0", "piper", "ru")+".wav")
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("recently used file must survive eviction: %v", err)
	}
}

func TestTTSCacheCountsExistingFilesOnStartup(t *testing.T) {
	dataDir := t.TempDir()
	dir := filepath.Join(dataDir, "tts_cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("old%d.wav", i)), make([]byte, 1000), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tc, err := NewTTSCache(dataDir, NewClient("", "", "", ""))
	if err != nil {
		t.Fatalf("NewTTSCache: %v", err)
	}
	tc.SetMaxBytes(2000) // existing 4000 bytes => evict down to 1800
	if total, _ := cacheDirSize(t, dir); total > 2000 {
		t.Fatalf("pre-existing cache must be trimmed on SetMaxBytes, still %d bytes", total)
	}
}
