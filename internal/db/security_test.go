package db

import (
	"errors"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.UpsertUser(t.Context(), 7, "u", "U"); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	return store
}

func TestSaveSRSCardOnlyWhenDue(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, TashkentTZ)

	if _, err := store.EnrollWords(ctx, 7, []string{"w1"}, 10, now); err != nil {
		t.Fatalf("EnrollWords: %v", err)
	}
	card, err := store.GetSRSCard(ctx, 7, "w1")
	if err != nil {
		t.Fatalf("GetSRSCard: %v", err)
	}
	card.NextReviewAt = now.Add(24 * time.Hour)
	u, err := store.SaveSRSCard(ctx, card, 5, now)
	if err != nil || u.XP != 5 {
		t.Fatalf("due review: xp=%d err=%v", u.XP, err)
	}

	// Card is now scheduled for tomorrow: reviewing it again must fail and award nothing.
	if _, err := store.SaveSRSCard(ctx, card, 5, now.Add(time.Minute)); !errors.Is(err, ErrCardNotDue) {
		t.Fatalf("expected ErrCardNotDue for a not-yet-due card, got %v", err)
	}
	// A word that was never enrolled is rejected too (no implicit insert).
	if _, err := store.SaveSRSCard(ctx, SRSCardRecord{TelegramID: 7, WordID: "ghost", EaseFactor: 2.5}, 5, now); !errors.Is(err, ErrCardNotDue) {
		t.Fatalf("expected ErrCardNotDue for an unenrolled word, got %v", err)
	}
	if u, _ := store.GetUser(ctx, 7); u.XP != 5 {
		t.Fatalf("rejected reviews must not award XP, xp=%d", u.XP)
	}

	// Once due again, the review goes through.
	if _, err := store.SaveSRSCard(ctx, card, 5, now.Add(25*time.Hour)); err != nil {
		t.Fatalf("review after due time: %v", err)
	}
}

func TestWebQuizSessionIsSingleUse(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()

	if _, err := store.TakeWebQuizSession(ctx, 7, "daily"); !errors.Is(err, ErrNoQuizSession) {
		t.Fatalf("expected ErrNoQuizSession before issuing, got %v", err)
	}
	if err := store.SaveWebQuizSession(ctx, 7, "daily", []string{"q1", "q2"}); err != nil {
		t.Fatalf("SaveWebQuizSession: %v", err)
	}
	// Re-issuing replaces the previous session.
	if err := store.SaveWebQuizSession(ctx, 7, "daily", []string{"q3"}); err != nil {
		t.Fatalf("SaveWebQuizSession (replace): %v", err)
	}
	ids, err := store.TakeWebQuizSession(ctx, 7, "daily")
	if err != nil || len(ids) != 1 || ids[0] != "q3" {
		t.Fatalf("TakeWebQuizSession: ids=%v err=%v", ids, err)
	}
	if _, err := store.TakeWebQuizSession(ctx, 7, "daily"); !errors.Is(err, ErrNoQuizSession) {
		t.Fatalf("second take must fail, got %v", err)
	}
}

func TestBotQuizSessionCASAndDelete(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()

	if err := store.SaveQuizSession(ctx, 7, `{"index":0}`); err != nil {
		t.Fatalf("SaveQuizSession: %v", err)
	}
	if ok, err := store.UpdateQuizSession(ctx, 7, `{"index":0}`, `{"index":1}`); err != nil || !ok {
		t.Fatalf("first CAS should win: ok=%v err=%v", ok, err)
	}
	if ok, _ := store.UpdateQuizSession(ctx, 7, `{"index":0}`, `{"index":1}`); ok {
		t.Fatal("stale CAS must lose")
	}
	if deleted, err := store.DeleteQuizSession(ctx, 7); err != nil || !deleted {
		t.Fatalf("first delete: deleted=%v err=%v", deleted, err)
	}
	if deleted, _ := store.DeleteQuizSession(ctx, 7); deleted {
		t.Fatal("second delete must report nothing deleted")
	}
}

func TestQuizAttemptCountAndAIRefund(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()
	now := time.Now()

	for _, typ := range []string{"daily", "daily", "placement"} {
		if _, err := store.RecordQuizAttempt(ctx, 7, typ, 1, 5, 0, now); err != nil {
			t.Fatalf("RecordQuizAttempt: %v", err)
		}
	}
	if n, err := store.CountQuizAttemptsToday(ctx, 7, "daily", now); err != nil || n != 2 {
		t.Fatalf("expected 2 daily attempts today, got %d (err=%v)", n, err)
	}
	if n, _ := store.CountQuizAttemptsToday(ctx, 7, "daily", now.Add(48*time.Hour)); n != 0 {
		t.Fatalf("attempts from two days ago must not count, got %d", n)
	}

	if _, _, err := store.CheckAndIncrementAIRateLimit(ctx, 7, 3, now); err != nil {
		t.Fatalf("CheckAndIncrementAIRateLimit: %v", err)
	}
	for i := 0; i < 2; i++ { // second refund must not go below zero
		if err := store.RefundAIRequest(ctx, 7, now); err != nil {
			t.Fatalf("RefundAIRequest: %v", err)
		}
	}
	if act, _ := store.GetTodayActivity(ctx, 7, now); act.AIRequests != 0 {
		t.Fatalf("expected ai_requests=0 after refund, got %d", act.AIRequests)
	}
}
