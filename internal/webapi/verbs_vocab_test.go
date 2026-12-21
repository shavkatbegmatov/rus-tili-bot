package webapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"rus_tili_bot/internal/bot"
)

func TestVerbsFlowAndReplayProtection(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	listRec := serve(t, h, http.MethodGet, "/api/v1/verbs", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/verbs: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Topics []struct {
			ID string `json:"id"`
		} `json:"topics"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode verbs: %v", err)
	}
	if len(listResp.Topics) != 5 {
		t.Fatalf("expected 5 verb topics, got %d", len(listResp.Topics))
	}

	startRec := serve(t, h, http.MethodPost, "/api/v1/verbs/start", map[string]any{"mode": "conj1"}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start verbs: %d %s", startRec.Code, startRec.Body.String())
	}
	var startResp struct {
		Drills []struct {
			ID string `json:"id"`
		} `json:"drills"`
	}
	_ = json.Unmarshal(startRec.Body.Bytes(), &startResp)
	if len(startResp.Drills) != bot.VerbSessionSize {
		t.Fatalf("expected %d drills, got %d", bot.VerbSessionSize, len(startResp.Drills))
	}

	answers := make([]map[string]any, 0, len(startResp.Drills))
	for _, d := range startResp.Drills {
		full := srv.catalog.VerbDrillByID[d.ID]
		answers = append(answers, map[string]any{"drill_id": d.ID, "selected_index": full.CorrectIndex})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/verbs/submit", map[string]any{"answers": answers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit verbs: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score     int `json:"score"`
		XPAwarded int `json:"xp_awarded"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.Score != len(startResp.Drills) || subResp.XPAwarded != len(startResp.Drills)*bot.VerbXPPerCorrect {
		t.Fatalf("unexpected verb score/xp: %+v", subResp)
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/verbs/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay verbs: expected 409, got %d", rec.Code)
	}
}

func TestCustomWordsVocabSearchAndTTSAllowlist(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// Create custom word and verify SRS enroll + TTS allowlist.
	createRec := serve(t, h, http.MethodPost, "/api/v1/vocab/custom", map[string]any{
		"ru": "Добросовестно",
		"uz": "Vijdonan",
	}, nil)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create custom word: %d %s", createRec.Code, createRec.Body.String())
	}
	var cResp struct {
		Word struct {
			WordID string `json:"word_id"`
			Ru     string `json:"ru"`
		} `json:"word"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &cResp)
	if !srv.ttsAllowed(t.Context(), devUserID, "Добросовестно") {
		t.Fatal("expected custom word Russian text to be allowed for TTS")
	}

	// Custom word appears in SRS due even with level filter.
	dueRec := serve(t, h, http.MethodGet, "/api/v1/srs/due?level=B1", nil, nil)
	if dueRec.Code != http.StatusOK {
		t.Fatalf("GET srs/due: %d", dueRec.Code)
	}
	if !jsonContainsWordID(dueRec.Body.Bytes(), cResp.Word.WordID) {
		t.Fatalf("expected custom word %s in due cards: %s", cResp.Word.WordID, dueRec.Body.String())
	}

	// Vocab search endpoint returns filtered words and topics.
	vRec := serve(t, h, http.MethodGet, "/api/v1/vocab?level=A1", nil, nil)
	if vRec.Code != http.StatusOK {
		t.Fatalf("GET vocab: %d", vRec.Code)
	}
	var vResp struct {
		Words  []struct{ ID string `json:"id"` } `json:"words"`
		Topics []string `json:"topics"`
	}
	_ = json.Unmarshal(vRec.Body.Bytes(), &vResp)
	if len(vResp.Words) == 0 || len(vResp.Topics) == 0 {
		t.Fatalf("expected non-empty vocab search: %d words, %d topics", len(vResp.Words), len(vResp.Topics))
	}

	// Enroll a specific built-in word.
	if rec := serve(t, h, http.MethodPost, "/api/v1/srs/enroll-word", map[string]any{"word_id": vResp.Words[0].ID}, nil); rec.Code != http.StatusOK {
		t.Fatalf("enroll-word: %d %s", rec.Code, rec.Body.String())
	}

	// Delete custom word.
	if rec := serve(t, h, http.MethodDelete, "/api/v1/vocab/custom/"+cResp.Word.WordID, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete custom word: %d %s", rec.Code, rec.Body.String())
	}
}

func jsonContainsWordID(raw []byte, id string) bool {
	var parsed struct {
		Cards []struct {
			Word struct {
				ID string `json:"id"`
			} `json:"word"`
		} `json:"cards"`
	}
	_ = json.Unmarshal(raw, &parsed)
	for _, c := range parsed.Cards {
		if c.Word.ID == id {
			return true
		}
	}
	return false
}
