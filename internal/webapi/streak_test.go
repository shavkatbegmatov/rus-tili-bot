package webapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"rus_tili_bot/internal/db"
)

func TestWeeklyLeaderboardAPI(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	ctx := t.Context()
	if _, err := srv.store.UpsertUser(ctx, 424242, "secret_handle", "Ali"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.AddXPAndUpdateStreak(ctx, 424242, 70, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	serve(t, h, http.MethodGet, "/api/v1/me", nil, nil) // creates the dev user

	rec := serve(t, h, http.MethodGet, "/api/v1/leaderboard?period=week", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("weekly leaderboard: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, leak := range []string{"telegram_id", "username", "424242", "secret_handle"} {
		if strings.Contains(body, leak) {
			t.Fatalf("weekly leaderboard must not expose %q: %s", leak, body)
		}
	}
	got := decode[struct {
		Period   string `json:"period"`
		YourRank int    `json:"your_rank"`
		Entries  []struct {
			FirstName string `json:"first_name"`
			XP        int    `json:"xp"`
		} `json:"entries"`
	}](t, rec)
	if got.Period != "week" || got.YourRank != 0 || len(got.Entries) != 1 || got.Entries[0].FirstName != "Ali" || got.Entries[0].XP != 70 {
		t.Fatalf("weekly leaderboard: %+v", got)
	}
}

func TestBuyStreakFreezeAPI(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	type meResp struct {
		User          db.User `json:"user"`
		FreezeCost    int     `json:"streak_freeze_cost"`
		MaxFreezes    int     `json:"max_streak_freezes"`
		FreezesAtRisk int     `json:"freezes_at_risk"`
	}
	me := decode[meResp](t, serve(t, h, http.MethodGet, "/api/v1/me", nil, nil))
	if me.FreezeCost <= 0 || me.MaxFreezes <= 0 || me.User.StreakFreezes != 0 {
		t.Fatalf("me: %+v", me)
	}

	rec := serve(t, h, http.MethodPost, "/api/v1/streak/freeze", map[string]any{"have": 0}, nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "XP yetarli emas") {
		t.Fatalf("buying without XP: %d %s", rec.Code, rec.Body.String())
	}

	if _, err := srv.store.AddXPAndUpdateStreak(t.Context(), devUserID, me.FreezeCost, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	rec = serve(t, h, http.MethodPost, "/api/v1/streak/freeze", map[string]any{"have": 0}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("buy: %d %s", rec.Code, rec.Body.String())
	}
	if u := decode[struct {
		User db.User `json:"user"`
	}](t, rec).User; u.StreakFreezes != 1 || u.XP != 0 {
		t.Fatalf("after buying: %+v", u)
	}
	// A replayed request with the old count buys nothing.
	if rec = serve(t, h, http.MethodPost, "/api/v1/streak/freeze", map[string]any{"have": 0}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay: %d %s", rec.Code, rec.Body.String())
	}
}
