package db

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestBackupSnapshotsAndRotation(t *testing.T) {
	store := openTestStore(t) // has user 7
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "backups")
	base := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

	if last, err := LatestBackupTime(dir); err != nil || !last.IsZero() {
		t.Fatalf("no backups yet: last=%v err=%v", last, err)
	}
	// Files that are not snapshots must survive rotation.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notes.txt", "rus_tili_bot-manual.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var paths []string
	for i := 0; i < 4; i++ {
		p, err := store.Backup(ctx, dir, 3, base.Add(time.Duration(i)*24*time.Hour))
		if err != nil {
			t.Fatalf("Backup %d: %v", i, err)
		}
		paths = append(paths, p)
	}

	names, err := listBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 3 || names[0] != filepath.Base(paths[1]) || names[2] != filepath.Base(paths[3]) {
		t.Fatalf("expected the 3 newest snapshots, got %v", names)
	}
	for _, name := range []string{"notes.txt", "rus_tili_bot-manual.db"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s must not be touched: %v", name, err)
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(matches) != 0 {
		t.Fatalf("temporary files left behind: %v", matches)
	}
	if last, _ := LatestBackupTime(dir); !last.Equal(base.Add(72 * time.Hour)) {
		t.Fatalf("LatestBackupTime=%v", last)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(paths[3])
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("snapshot must be owner-only, got %v", perm)
		}
	}

	// A snapshot is a complete database: restoring it brings the data back.
	restoreDir := t.TempDir()
	raw, err := os.ReadFile(paths[3])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restoreDir, "rus_tili_bot.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(restoreDir)
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer restored.Close()
	if u, err := restored.GetUser(ctx, 7); err != nil || u.TelegramID != 7 {
		t.Fatalf("restored snapshot lacks user 7: %+v err=%v", u, err)
	}
}

func TestBackupIfStaleFollowsExistingSnapshots(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "backups")
	start := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

	if p, err := store.BackupIfStale(ctx, dir, 24*time.Hour, 7, start); err != nil || p == "" {
		t.Fatalf("first run must back up: path=%q err=%v", p, err)
	}
	// A restart a few hours later (e.g. a deploy) must not add another snapshot.
	if p, err := store.BackupIfStale(ctx, dir, 24*time.Hour, 7, start.Add(5*time.Hour)); err != nil || p != "" {
		t.Fatalf("fresh snapshot exists, expected no backup: path=%q err=%v", p, err)
	}
	if p, err := store.BackupIfStale(ctx, dir, 24*time.Hour, 7, start.Add(24*time.Hour)); err != nil || p == "" {
		t.Fatalf("a day later a new snapshot is due: path=%q err=%v", p, err)
	}
	if names, _ := listBackups(dir); len(names) != 2 {
		t.Fatalf("expected 2 snapshots, got %v", names)
	}
}
