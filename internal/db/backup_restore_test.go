package db

import (
	"database/sql"
	"testing"
	"time"
)

func TestBackupIntegrityAndRestoreCounts(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	ctx := t.Context()
	now := time.Now()
	_, err = store.UpsertUser(ctx, 5001, "tester", "Tester")
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}
	if _, _, err := store.CompleteLesson(ctx, 5001, "a1_01", 25, now); err != nil {
		t.Fatalf("complete lesson: %v", err)
	}
	if _, err := store.EnrollWords(ctx, 5001, []string{"w_a1_01", "w_a1_02"}, 5, now); err != nil {
		t.Fatalf("enroll words: %v", err)
	}
	if _, _, err := store.CompleteStory(ctx, 5001, "st_a1_01", 3, 3, 30, now); err != nil {
		t.Fatalf("complete story: %v", err)
	}
	if _, _, _, err := store.RecordExamAttempt(ctx, 5001, "A1", 12, 15, true, 180, now); err != nil {
		t.Fatalf("record exam: %v", err)
	}
	if _, err := store.CreateDuel(ctx, 5001, "A1", []string{"q_a1_01"}); err != nil {
		t.Fatalf("create duel: %v", err)
	}

	snapPath, err := store.Backup(ctx, t.TempDir(), 3, now)
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}
	restored, err := sql.Open("sqlite", snapPath)
	if err != nil {
		t.Fatalf("open backup snapshot: %v", err)
	}
	defer restored.Close()

	var integrity string
	if err := restored.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("backup integrity check failed: %q err=%v", integrity, err)
	}

	checks := map[string]int{
		"users":           1,
		"user_lessons":    1,
		"user_srs":        2,
		"user_stories":    1,
		"user_exams":      1,
		"quiz_challenges": 1,
	}
	for table, want := range checks {
		var got int
		if err := restored.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if got != want {
			t.Fatalf("table %s: want %d rows, got %d", table, want, got)
		}
	}
}
