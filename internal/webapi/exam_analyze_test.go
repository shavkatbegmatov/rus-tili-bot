package webapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"rus_tili_bot/internal/db"
)

func TestExamFlowCertificateAndWordCache(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	ctx := t.Context()

	// Start exam — must not leak correct_index.
	startRec := serve(t, h, http.MethodGet, "/api/v1/exam/start?level=A1", nil, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("exam start: %d %s", startRec.Code, startRec.Body.String())
	}
	if strings.Contains(startRec.Body.String(), "correct_index") {
		t.Fatal("exam start leaked correct_index")
	}
	var started struct {
		Level     string `json:"level"`
		Questions []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(startRec.Body.Bytes(), &started)
	if started.Level != "A1" || len(started.Questions) != 15 {
		t.Fatalf("unexpected exam: level=%s count=%d", started.Level, len(started.Questions))
	}

	// Build perfect answers.
	answers := make([]map[string]any, 0, len(started.Questions))
	for _, pq := range started.Questions {
		idx := 0
		switch pq.Kind {
		case "case":
			idx = srv.catalog.CaseDrillByID[pq.ID].CorrectIndex
		case "verb":
			idx = srv.catalog.VerbDrillByID[pq.ID].CorrectIndex
		default:
			idx = srv.catalog.QuizByID[pq.ID].CorrectIndex
		}
		answers = append(answers, map[string]any{"id": pq.ID, "kind": pq.Kind, "selected_index": idx})
	}

	sub1 := serve(t, h, http.MethodPost, "/api/v1/exam/submit", map[string]any{
		"level": "A1", "duration_sec": 120, "answers": answers,
	}, nil)
	if sub1.Code != http.StatusOK {
		t.Fatalf("exam submit 1: %d %s", sub1.Code, sub1.Body.String())
	}
	var r1 struct {
		Passed    bool `json:"passed"`
		FirstPass bool `json:"first_pass"`
		XPAwarded int  `json:"xp_awarded"`
	}
	_ = json.Unmarshal(sub1.Body.Bytes(), &r1)
	if !r1.Passed || !r1.FirstPass || r1.XPAwarded != db.ExamFirstPassXP {
		t.Fatalf("unexpected first pass: %+v", r1)
	}

	// Repeat pass awards practice XP only.
	sub2 := serve(t, h, http.MethodPost, "/api/v1/exam/submit", map[string]any{
		"level": "A1", "duration_sec": 90, "answers": answers,
	}, nil)
	var r2 struct {
		Passed    bool `json:"passed"`
		FirstPass bool `json:"first_pass"`
		XPAwarded int  `json:"xp_awarded"`
	}
	_ = json.Unmarshal(sub2.Body.Bytes(), &r2)
	if !r2.Passed || r2.FirstPass || r2.XPAwarded != db.ExamPracticeXP {
		t.Fatalf("unexpected repeat pass: %+v", r2)
	}

	// Passing A1 exam unlocks A1 certificate in dashboard.
	dashRec := serve(t, h, http.MethodGet, "/api/v1/me/dashboard", nil, nil)
	var dash struct {
		CompletedLevels []string `json:"completed_levels"`
	}
	_ = json.Unmarshal(dashRec.Body.Bytes(), &dash)
	foundA1 := false
	for _, lvl := range dash.CompletedLevels {
		if lvl == "A1" {
			foundA1 = true
		}
	}
	if !foundA1 {
		t.Fatalf("expected A1 in completed_levels after passing exam, got %v", dash.CompletedLevels)
	}

	// Cached word analysis returns 200 without requiring Gemini API key.
	_ = srv.store.SaveWordAnalysis(ctx, "книга", "кни́га — kitob (ayol jinsi)")
	anRec := serve(t, h, http.MethodPost, "/api/v1/vocab/analyze", map[string]any{"word": "Книга"}, nil)
	if anRec.Code != http.StatusOK {
		t.Fatalf("cached word analyze failed: %d %s", anRec.Code, anRec.Body.String())
	}
	if !strings.Contains(anRec.Body.String(), `"cached":true`) {
		t.Fatalf("expected cached=true, got %s", anRec.Body.String())
	}

	// Verify rate limiter blocks excessive bursts.
	rl := newRateLimiter(1, 2)
	if !rl.allow("k") || !rl.allow("k") || rl.allow("k") {
		t.Fatal("rate limiter did not block 3rd burst request")
	}

	// Check PWA manifest and service worker are served.
	if rec := serve(t, h, http.MethodGet, "/manifest.webmanifest", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("manifest.webmanifest: %d", rec.Code)
	}
	if rec := serve(t, h, http.MethodGet, "/sw.js", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("sw.js: %d", rec.Code)
	}
}
