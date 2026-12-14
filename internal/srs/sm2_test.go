package srs

import (
	"testing"
	"time"
)

func TestReviewRatings(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	initial := CardState{EaseFactor: 2.5}

	// First Good -> 1 day, Second Good -> 6 days, Third Good -> 15 days.
	s1 := Review(initial, RatingGood, now)
	if s1.Repetitions != 1 || s1.IntervalDays != 1 {
		t.Fatalf("expected rep=1 interval=1, got %+v", s1)
	}
	s2 := Review(s1, RatingGood, now)
	if s2.Repetitions != 2 || s2.IntervalDays != 6 {
		t.Fatalf("expected rep=2 interval=6, got %+v", s2)
	}
	s3 := Review(s2, RatingGood, now)
	if s3.Repetitions != 3 || s3.IntervalDays != 15 {
		t.Fatalf("expected rep=3 interval=15, got %+v", s3)
	}

	// Again resets repetitions and increments lapses, respecting ease floor 1.3.
	again := Review(s3, RatingAgain, now)
	if again.Repetitions != 0 || again.IntervalDays != 0 || again.Lapses != 1 {
		t.Fatalf("expected reset on Again, got %+v", again)
	}
	if again.NextReviewAt.Sub(now) != 10*time.Minute {
		t.Fatalf("expected +10m retry on Again, got %v", again.NextReviewAt.Sub(now))
	}

	lowEase := CardState{Repetitions: 2, IntervalDays: 6, EaseFactor: 1.35}
	floored := Review(lowEase, RatingAgain, now)
	if floored.EaseFactor != 1.3 {
		t.Fatalf("expected ease factor floor 1.3, got %v", floored.EaseFactor)
	}

	// Hard and Easy checks.
	hard := Review(initial, RatingHard, now)
	if hard.IntervalDays != 1 || hard.EaseFactor != 2.35 {
		t.Fatalf("unexpected Hard result: %+v", hard)
	}
	easy := Review(initial, RatingEasy, now)
	if easy.IntervalDays != 4 || easy.EaseFactor != 2.65 {
		t.Fatalf("unexpected Easy result: %+v", easy)
	}

	if lbl := FormatIntervalUz(RatingAgain, initial, now); lbl != "10 daq" {
		t.Fatalf("expected '10 daq', got %q", lbl)
	}
	if lbl := FormatIntervalUz(RatingGood, s1, now); lbl != "6 kun" {
		t.Fatalf("expected '6 kun', got %q", lbl)
	}
}
