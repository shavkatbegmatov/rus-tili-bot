package webapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestDashboardAchievementsQuestsAndClaim(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	ctx := t.Context()

	// Create demo user and complete 2 lessons so q_lessons & first_lesson unlock.
	_ = serve(t, h, http.MethodGet, "/api/v1/me", nil, nil)
	now := time.Now()
	_, _, err := srv.store.CompleteLesson(ctx, 100001, srv.catalog.AllLessons[0].ID, 20, now)
	if err != nil {
		t.Fatalf("complete lesson 1: %v", err)
	}
	_, _, err = srv.store.CompleteLesson(ctx, 100001, srv.catalog.AllLessons[1].ID, 20, now)
	if err != nil {
		t.Fatalf("complete lesson 2: %v", err)
	}

	rec := serve(t, h, http.MethodGet, "/api/v1/me/dashboard", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET dashboard: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Activity14D []struct {
			Date     string `json:"date"`
			XPEarned int    `json:"xp_earned"`
		} `json:"activity_14d"`
		Achievements []struct {
			ID       string `json:"id"`
			Unlocked bool   `json:"unlocked"`
		} `json:"achievements"`
		WeeklyQuests []struct {
			ID        string `json:"id"`
			Completed bool   `json:"completed"`
			Claimed   bool   `json:"claimed"`
		} `json:"weekly_quests"`
		Recommendation struct {
			Target string `json:"target"`
		} `json:"recommendation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if len(resp.Activity14D) != 14 {
		t.Fatalf("expected 14 activity days, got %d", len(resp.Activity14D))
	}
	if len(resp.Achievements) != 10 {
		t.Fatalf("expected 10 badges, got %d", len(resp.Achievements))
	}
	firstUnlocked := false
	for _, b := range resp.Achievements {
		if b.ID == "first_lesson" && b.Unlocked {
			firstUnlocked = true
		}
	}
	if !firstUnlocked {
		t.Fatal("expected first_lesson badge to be unlocked")
	}
	if resp.Recommendation.Target == "" {
		t.Fatal("expected non-empty recommendation target")
	}

	// Claim completed quest once.
	claim1 := serve(t, h, http.MethodPost, "/api/v1/quests/q_lessons/claim", nil, nil)
	if claim1.Code != http.StatusOK {
		t.Fatalf("first claim failed: %d %s", claim1.Code, claim1.Body.String())
	}
	claim2 := serve(t, h, http.MethodPost, "/api/v1/quests/q_lessons/claim", nil, nil)
	if claim2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate claim, got %d %s", claim2.Code, claim2.Body.String())
	}
	// Uncompleted quest must return 400.
	claimBad := serve(t, h, http.MethodPost, "/api/v1/quests/q_words/claim", nil, nil)
	if claimBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on incomplete quest, got %d", claimBad.Code)
	}
}
