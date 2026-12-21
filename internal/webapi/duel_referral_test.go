package webapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"rus_tili_bot/internal/db"
)

func TestDuelFlowAndReferralAutoReward(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	ctx := t.Context()

	// Create referrer user and invitee (demo user 100001).
	_, err := srv.store.UpsertUser(ctx, 200002, "refuser", "Referrer")
	if err != nil {
		t.Fatalf("upsert referrer: %v", err)
	}
	_ = serve(t, h, http.MethodGet, "/api/v1/me", nil, nil)
	set, err := srv.store.SetReferredBy(ctx, 100001, 200002)
	if err != nil || !set {
		t.Fatalf("set referred by failed: set=%v err=%v", set, err)
	}
	// Self-referral must be ignored.
	selfSet, _ := srv.store.SetReferredBy(ctx, 200002, 200002)
	if selfSet {
		t.Fatal("self-referral should be rejected")
	}

	// Create a duel via API.
	createRec := serve(t, h, http.MethodPost, "/api/v1/duel/create", nil, nil)
	if createRec.Code != http.StatusOK {
		t.Fatalf("create duel: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Code      string `json:"code"`
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.Code == "" || len(created.Questions) != 5 {
		t.Fatalf("unexpected duel created: %+v", created)
	}

	// Submit all correct answers.
	answers := make([]map[string]any, 0, len(created.Questions))
	for _, pq := range created.Questions {
		q := srv.catalog.QuizByID[pq.ID]
		answers = append(answers, map[string]any{"question_id": pq.ID, "selected_index": q.CorrectIndex})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/duel/"+created.Code+"/submit", map[string]any{"answers": answers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit duel: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score     int  `json:"score"`
		Recorded  bool `json:"recorded"`
		XPAwarded int  `json:"xp_awarded"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.Score != 5 || !subResp.Recorded || subResp.XPAwarded != 5*duelXPPerCorrect {
		t.Fatalf("unexpected duel submit: %+v", subResp)
	}

	// Duplicate submit must not record again.
	sub2 := serve(t, h, http.MethodPost, "/api/v1/duel/"+created.Code+"/submit", map[string]any{"answers": answers}, nil)
	_ = json.Unmarshal(sub2.Body.Bytes(), &subResp)
	if subResp.Recorded || subResp.XPAwarded != 0 {
		t.Fatalf("expected duplicate duel submit ignored: %+v", subResp)
	}

	// Referrer and invitee should both have received ReferralBonusXP automatically.
	refUser, _ := srv.store.GetUser(ctx, 200002)
	if refUser.XP != db.ReferralBonusXP {
		t.Fatalf("expected referrer XP %d, got %d", db.ReferralBonusXP, refUser.XP)
	}
	refCount, _ := srv.store.CountReferrals(ctx, 200002)
	if refCount != 1 {
		t.Fatalf("expected 1 referral, got %d", refCount)
	}

	// Second XP gain must not double-reward referral.
	_, _ = srv.store.AddXPAndUpdateStreak(ctx, 100001, 10, 0, 0, time.Now())
	refUserAfter, _ := srv.store.GetUser(ctx, 200002)
	if refUserAfter.XP != db.ReferralBonusXP {
		t.Fatalf("referral bonus double-awarded: got %d", refUserAfter.XP)
	}
}
