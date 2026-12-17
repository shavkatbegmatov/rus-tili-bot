package db

import (
	"errors"
	"testing"
	"time"

	"rus_tili_bot/internal/srs"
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
	u, _, err := store.SaveSRSCard(ctx, card, 5, now)
	if err != nil || u.XP != 5 {
		t.Fatalf("due review: xp=%d err=%v", u.XP, err)
	}

	// Card is now scheduled for tomorrow: reviewing it again must fail and award nothing.
	if _, _, err := store.SaveSRSCard(ctx, card, 5, now.Add(time.Minute)); !errors.Is(err, ErrCardNotDue) {
		t.Fatalf("expected ErrCardNotDue for a not-yet-due card, got %v", err)
	}
	// A word that was never enrolled is rejected too (no implicit insert).
	if _, _, err := store.SaveSRSCard(ctx, SRSCardRecord{TelegramID: 7, WordID: "ghost", EaseFactor: 2.5}, 5, now); !errors.Is(err, ErrCardNotDue) {
		t.Fatalf("expected ErrCardNotDue for an unenrolled word, got %v", err)
	}
	if u, _ := store.GetUser(ctx, 7); u.XP != 5 {
		t.Fatalf("rejected reviews must not award XP, xp=%d", u.XP)
	}

	// Once due again, the review goes through.
	if _, _, err := store.SaveSRSCard(ctx, card, 5, now.Add(25*time.Hour)); err != nil {
		t.Fatalf("review after due time: %v", err)
	}
}

// reviewWord rates the enrolled word at the given time like the bot and Mini App do and returns
// the XP that was awarded.
func reviewWord(t *testing.T, store *Store, wordID string, rating int, at time.Time) int {
	t.Helper()
	card, err := store.GetSRSCard(t.Context(), 7, wordID)
	if err != nil {
		t.Fatalf("GetSRSCard: %v", err)
	}
	next := srs.Review(srs.CardState{
		Repetitions:  card.Repetitions,
		IntervalDays: card.IntervalDays,
		EaseFactor:   card.EaseFactor,
		Lapses:       card.Lapses,
		NextReviewAt: card.NextReviewAt,
	}, rating, at)
	card.Repetitions, card.IntervalDays, card.EaseFactor = next.Repetitions, next.IntervalDays, next.EaseFactor
	card.Lapses, card.NextReviewAt = next.Lapses, next.NextReviewAt
	_, xp, err := store.SaveSRSCard(t.Context(), card, srs.ReviewXP, at)
	if err != nil {
		t.Fatalf("review %s at %s: %v", wordID, at, err)
	}
	return xp
}

func TestSRSReviewXPOncePerCardPerDay(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, TashkentTZ)
	if _, err := store.EnrollWords(ctx, 7, []string{"w1", "w2"}, 10, now); err != nil {
		t.Fatalf("EnrollWords: %v", err)
	}

	// "Again" brings the card back every 10 minutes, but only the first review of the day pays.
	at := now
	if xp := reviewWord(t, store, "w1", srs.RatingAgain, at); xp != srs.ReviewXP {
		t.Fatalf("first review of the day: xp=%d", xp)
	}
	for i := 0; i < 3; i++ {
		at = at.Add(11 * time.Minute)
		if xp := reviewWord(t, store, "w1", srs.RatingAgain, at); xp != 0 {
			t.Fatalf("repeat review %d the same day: xp=%d", i+1, xp)
		}
	}
	at = at.Add(11 * time.Minute)
	if xp := reviewWord(t, store, "w1", srs.RatingGood, at); xp != 0 {
		t.Fatalf("recovering the card the same day: xp=%d", xp)
	}
	// Good schedules it for tomorrow: the next day's review pays again.
	if xp := reviewWord(t, store, "w1", srs.RatingGood, at.Add(24*time.Hour)); xp != srs.ReviewXP {
		t.Fatalf("next day's review: xp=%d", xp)
	}

	// The day is the Tashkent calendar day (UTC+5), not the UTC one: 23:55 and 00:06 are
	// different days here although both fall on the same UTC date.
	lateEvening := time.Date(2026, 12, 18, 23, 55, 0, 0, TashkentTZ)
	if xp := reviewWord(t, store, "w2", srs.RatingAgain, lateEvening); xp != srs.ReviewXP {
		t.Fatalf("late evening review: xp=%d", xp)
	}
	if xp := reviewWord(t, store, "w2", srs.RatingAgain, lateEvening.Add(11*time.Minute)); xp != srs.ReviewXP {
		t.Fatalf("review after Tashkent midnight: xp=%d", xp)
	}

	if u, _ := store.GetUser(ctx, 7); u.XP != 4*srs.ReviewXP {
		t.Fatalf("total XP: got %d, want %d", u.XP, 4*srs.ReviewXP)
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

func TestLatestAIModelReply(t *testing.T) {
	store := openTestStore(t)
	ctx := t.Context()

	if got, err := store.LatestAIModelReply(ctx, 7); err != nil || got != "" {
		t.Fatalf("no replies yet: got %q, err=%v", got, err)
	}
	for _, m := range []struct{ mode, role, content string }{
		{"chat", "user", "Как дела?"},
		{"chat", "model", "Хорошо!"},
		{"fix", "user", "Я идти"},
		{"fix", "model", "Я иду."},
		{"fix", "user", "Спасибо"},
	} {
		if err := store.AddAIMessage(ctx, 7, m.mode, m.role, m.content); err != nil {
			t.Fatalf("AddAIMessage: %v", err)
		}
	}
	if got, err := store.LatestAIModelReply(ctx, 7); err != nil || got != "Я иду." {
		t.Fatalf("latest model reply across modes: got %q, err=%v", got, err)
	}
}
