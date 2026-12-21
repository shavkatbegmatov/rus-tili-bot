package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
)

func TestUpdateSettings(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// Empty body rejected.
	if rec := serve(t, h, http.MethodPost, "/api/v1/me/settings", map[string]any{}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty settings: expected 400, got %d", rec.Code)
	}
	// Out-of-range values rejected.
	if rec := serve(t, h, http.MethodPost, "/api/v1/me/settings", map[string]any{"reminder_hour": 24}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad hour: expected 400, got %d", rec.Code)
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/me/settings", map[string]any{"daily_goal_xp": 5}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad goal: expected 400, got %d", rec.Code)
	}
	// Valid update persisted.
	rec := serve(t, h, http.MethodPost, "/api/v1/me/settings", map[string]any{"reminder_hour": -1, "daily_goal_xp": 100}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid settings: expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		User struct {
			ReminderHour int `json:"reminder_hour"`
			DailyGoalXP  int `json:"daily_goal_xp"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.User.ReminderHour != -1 || resp.User.DailyGoalXP != 100 {
		t.Fatalf("unexpected settings: %+v", resp.User)
	}
}

func TestCasesFlowAndReplayProtection(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// List cases returns all 6 cases and no nulls.
	listRec := serve(t, h, http.MethodGet, "/api/v1/cases", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/cases: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Cases []struct {
			ID string `json:"id"`
		} `json:"cases"`
		ReviewCount int `json:"review_count"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Cases) != 6 {
		t.Fatalf("expected 6 cases, got %d", len(listResp.Cases))
	}

	// Submitting without starting returns 409.
	forged := map[string]any{"answers": []map[string]any{{"drill_id": "cs_nom_01", "selected_index": 0}}}
	if rec := serve(t, h, http.MethodPost, "/api/v1/cases/submit", forged, nil); rec.Code != http.StatusConflict {
		t.Fatalf("submit without session: expected 409, got %d", rec.Code)
	}

	// Start a nominative session; verify correct_index is NOT exposed.
	startRec := serve(t, h, http.MethodPost, "/api/v1/cases/start", map[string]any{"mode": "nom"}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start cases: %d %s", startRec.Code, startRec.Body.String())
	}
	if strings.Contains(startRec.Body.String(), "correct_index") {
		t.Fatal("start response leaked correct_index")
	}
	var startResp struct {
		Drills []struct {
			ID string `json:"id"`
		} `json:"drills"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &startResp); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	if len(startResp.Drills) != bot.CaseSessionSize {
		t.Fatalf("expected %d drills, got %d", bot.CaseSessionSize, len(startResp.Drills))
	}

	// Answer first drill wrong, rest right.
	answers := make([]map[string]any, 0, len(startResp.Drills))
	for i, d := range startResp.Drills {
		full := srv.catalog.CaseDrillByID[d.ID]
		sel := full.CorrectIndex
		if i == 0 {
			sel = (sel + 1) % len(full.Options)
		}
		answers = append(answers, map[string]any{"drill_id": d.ID, "selected_index": sel})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/cases/submit", map[string]any{"answers": answers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit cases: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score     int `json:"score"`
		Total     int `json:"total"`
		XPAwarded int `json:"xp_awarded"`
	}
	if err := json.Unmarshal(subRec.Body.Bytes(), &subResp); err != nil {
		t.Fatalf("decode submit: %v", err)
	}
	wantScore := len(startResp.Drills) - 1
	if subResp.Score != wantScore || subResp.XPAwarded != wantScore*bot.CaseXPPerCorrect {
		t.Fatalf("unexpected score/xp: %+v (want %d/%d)", subResp, wantScore, wantScore*bot.CaseXPPerCorrect)
	}

	// Replaying the same submission returns 409.
	if rec := serve(t, h, http.MethodPost, "/api/v1/cases/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay submit: expected 409, got %d", rec.Code)
	}

	// Review count should now be 1.
	listRec = serve(t, h, http.MethodGet, "/api/v1/cases", nil, nil)
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if listResp.ReviewCount != 1 {
		t.Fatalf("expected 1 review item, got %d", listResp.ReviewCount)
	}
}

func TestRolePlayFlowAndOmitsPersona(t *testing.T) {
	fakeGemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Отлично! Что ещё?\n🇺🇿 Ajoyib! Yana nima?"}]}}]}`))
	}))
	defer fakeGemini.Close()

	gemini := ai.NewClient("test-key", "gemini-3.5-flash-lite", "gemini-3.8-flash-tts", "Kore")
	gemini.SetBaseURL(fakeGemini.URL)
	srv := newTestServer(t, true, "wh-secret", gemini)
	h := srv.Handler()

	listRec := serve(t, h, http.MethodGet, "/api/v1/roleplay", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/roleplay: %d %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), "persona_ru") {
		t.Fatal("roleplay list leaked persona_ru")
	}

	// Start rp_cafe.
	startRec := serve(t, h, http.MethodPost, "/api/v1/roleplay/rp_cafe/start", nil, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start rp_cafe: %d %s", startRec.Code, startRec.Body.String())
	}
	if strings.Contains(startRec.Body.String(), "persona_ru") {
		t.Fatal("roleplay start leaked persona_ru")
	}

	// Send 3 messages so finish awards RolePlayFinishXP.
	for i := 0; i < bot.RolePlayMinTurnsForXP; i++ {
		rec := serve(t, h, http.MethodPost, "/api/v1/roleplay/rp_cafe/message", map[string]any{"message": "Здравствуйте!"}, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("turn %d failed: %d %s", i+1, rec.Code, rec.Body.String())
		}
	}

	// Finish awards bonus XP and clears history.
	finRec := serve(t, h, http.MethodPost, "/api/v1/roleplay/rp_cafe/finish", nil, nil)
	if finRec.Code != http.StatusOK {
		t.Fatalf("finish failed: %d %s", finRec.Code, finRec.Body.String())
	}
	var finResp struct {
		Turns     int    `json:"turns"`
		XPAwarded int    `json:"xp_awarded"`
		Review    string `json:"review"`
	}
	if err := json.Unmarshal(finRec.Body.Bytes(), &finResp); err != nil {
		t.Fatalf("decode finish: %v", err)
	}
	if finResp.Turns != bot.RolePlayMinTurnsForXP || finResp.XPAwarded != bot.RolePlayFinishXP || finResp.Review == "" {
		t.Fatalf("unexpected finish response: %+v", finResp)
	}
}
