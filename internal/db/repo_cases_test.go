package db

import (
	"testing"
	"time"
)

func TestCaseTrainerStore(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.UpsertUser(ctx, 7, "", "Test"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, TashkentTZ)

	if raw, err := store.GetCaseSession(ctx, 7); err != nil || raw != "" {
		t.Fatalf("no session yet: raw=%q err=%v", raw, err)
	}
	if err := store.SaveCaseSession(ctx, 7, `{"i":0}`); err != nil {
		t.Fatal(err)
	}

	// Wrong answer: session advances, the drill is flagged for review.
	ok, err := store.AnswerCaseItem(ctx, 7, `{"i":0}`, `{"i":1}`, "cs_gen_01", false, now)
	if err != nil || !ok {
		t.Fatalf("first answer: ok=%v err=%v", ok, err)
	}
	// A second tap on the same question no longer matches the session and records nothing.
	ok, err = store.AnswerCaseItem(ctx, 7, `{"i":0}`, `{"i":1}`, "cs_gen_01", true, now)
	if err != nil || ok {
		t.Fatalf("stale answer must be refused: ok=%v err=%v", ok, err)
	}
	if ok, err = store.AnswerCaseItem(ctx, 7, `{"i":1}`, `{"i":2}`, "cs_dat_01", false, now.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("second answer: ok=%v err=%v", ok, err)
	}

	review, err := store.CaseReviewItems(ctx, 7, 10)
	if err != nil || len(review) != 2 || review[0] != "cs_gen_01" || review[1] != "cs_dat_01" {
		t.Fatalf("review list (oldest mistake first) = %v, err=%v", review, err)
	}

	// A right answer later clears the flag but keeps the counts.
	if err := store.SaveCaseSession(ctx, 7, `{"i":5}`); err != nil {
		t.Fatal(err)
	}
	if ok, err = store.AnswerCaseItem(ctx, 7, `{"i":5}`, `{"i":6}`, "cs_gen_01", true, now.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("review answer: ok=%v err=%v", ok, err)
	}
	stats, err := store.CaseItemStats(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if st := stats["cs_gen_01"]; st.Correct != 1 || st.Wrong != 1 || st.NeedsReview {
		t.Fatalf("cs_gen_01 stats = %+v", st)
	}
	if st := stats["cs_dat_01"]; st.Correct != 0 || st.Wrong != 1 || !st.NeedsReview {
		t.Fatalf("cs_dat_01 stats = %+v", st)
	}
	if review, _ = store.CaseReviewItems(ctx, 7, 10); len(review) != 1 || review[0] != "cs_dat_01" {
		t.Fatalf("review after fix = %v", review)
	}

	if deleted, _ := store.DeleteCaseSession(ctx, 7, `{"i":5}`); deleted {
		t.Fatal("delete must not remove a session that changed meanwhile")
	}
	deleted, err := store.DeleteCaseSession(ctx, 7, `{"i":6}`)
	if err != nil || !deleted {
		t.Fatalf("delete: %v %v", deleted, err)
	}
	if deleted, _ = store.DeleteCaseSession(ctx, 7, `{"i":6}`); deleted {
		t.Fatal("second delete must report no session")
	}
}
