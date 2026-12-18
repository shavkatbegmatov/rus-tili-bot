package db

import (
	"fmt"
	"testing"
	"time"
)

func TestStoreWALAndLearningFlows(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()

	ctx := t.Context()
	mode, err := store.JournalMode(ctx)
	if err != nil || mode != "wal" {
		t.Fatalf("expected WAL journal mode, got %q (err=%v)", mode, err)
	}

	u, err := store.UpsertUser(ctx, 101, "aziz_uz", "Aziz")
	if err != nil {
		t.Fatalf("UpsertUser failed: %v", err)
	}
	if u.Level != "A1" || u.XP != 0 {
		t.Fatalf("unexpected initial user: %+v", u)
	}

	day1 := time.Date(2026, 12, 10, 12, 0, 0, 0, TashkentTZ)
	day2 := day1.Add(24 * time.Hour)
	day4 := day1.Add(72 * time.Hour)

	// Lesson completion awards XP only once.
	newly, u, err := store.CompleteLesson(ctx, 101, "a1_01", 20, day1)
	if err != nil || !newly || u.XP != 20 || u.StreakDays != 1 {
		t.Fatalf("first CompleteLesson unexpected: newly=%v user=%+v err=%v", newly, u, err)
	}
	newly2, u, err := store.CompleteLesson(ctx, 101, "a1_01", 20, day1)
	if err != nil || newly2 || u.XP != 20 {
		t.Fatalf("duplicate CompleteLesson should not double award: newly=%v user=%+v", newly2, u)
	}

	// Next day increments streak.
	u, err = store.AddXPAndUpdateStreak(ctx, 101, 10, 0, 0, day2)
	if err != nil || u.StreakDays != 2 || u.LongestStreak != 2 {
		t.Fatalf("expected streak=2 on day2, got %+v (err=%v)", u, err)
	}

	// Skipping a day resets current streak to 1 while preserving longest_streak=2.
	u, err = store.AddXPAndUpdateStreak(ctx, 101, 5, 0, 0, day4)
	if err != nil || u.StreakDays != 1 || u.LongestStreak != 2 {
		t.Fatalf("expected streak reset to 1 (longest 2), got %+v", u)
	}

	// SRS enroll, due query, and review persistence.
	added, err := store.EnrollWords(ctx, 101, []string{"w_a1_01", "w_a1_02"}, 10, day4)
	if err != nil || added != 2 {
		t.Fatalf("EnrollWords expected 2, got %d (err=%v)", added, err)
	}
	due, err := store.GetDueCards(ctx, 101, day4, 10)
	if err != nil || len(due) != 2 {
		t.Fatalf("GetDueCards expected 2, got %d (err=%v)", len(due), err)
	}
	card := due[0]
	card.Repetitions = 1
	card.IntervalDays = 1
	card.NextReviewAt = day4.Add(24 * time.Hour)
	u, _, err = store.SaveSRSCard(ctx, card, 5, day4)
	if err != nil || u.XP != 40 {
		t.Fatalf("SaveSRSCard unexpected user=%+v err=%v", u, err)
	}
	stats, err := store.GetSRSStats(ctx, 101, day4)
	if err != nil || stats.DueNow != 1 || stats.ReviewedToday != 1 {
		t.Fatalf("unexpected SRSStats: %+v (err=%v)", stats, err)
	}

	// AI history trimming to 20 messages + daily limit enforcement.
	for i := 0; i < 25; i++ {
		if err := store.AddAIMessage(ctx, 101, "chat", "user", fmt.Sprintf("msg-%d", i)); err != nil {
			t.Fatalf("AddAIMessage failed: %v", err)
		}
	}
	msgs, err := store.ListAIMessages(ctx, 101, "chat", 30)
	if err != nil || len(msgs) != 20 || msgs[0].Content != "msg-5" {
		t.Fatalf("expected the newest 20 messages, got %d (err=%v)", len(msgs), err)
	}
	if n, err := store.DeleteAIMessages(ctx, 101, "chat"); err != nil || n != 20 {
		t.Fatalf("DeleteAIMessages removed %d (err=%v), want 20", n, err)
	}
	if n, err := store.DeleteAIMessages(ctx, 101, "chat"); err != nil || n != 0 {
		t.Fatalf("second DeleteAIMessages removed %d (err=%v), want 0", n, err)
	}

	for i := 0; i < 2; i++ {
		allowed, _, err := store.CheckAndIncrementAIRateLimit(ctx, 101, 2, day4)
		if err != nil || !allowed {
			t.Fatalf("expected allowed=true on call %d, got %v (err=%v)", i, allowed, err)
		}
	}
	allowed, rem, err := store.CheckAndIncrementAIRateLimit(ctx, 101, 2, day4)
	if err != nil || allowed || rem != 0 {
		t.Fatalf("expected rate limit blocked on 3rd call, got allowed=%v rem=%d", allowed, rem)
	}
}
