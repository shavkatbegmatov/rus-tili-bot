package webapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"rus_tili_bot/internal/bot"
)

func TestVoiceReplySettingAndDictationFlow(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// Toggle voice_reply setting.
	rec := serve(t, h, http.MethodPost, "/api/v1/me/settings", map[string]any{"voice_reply": true}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings voice_reply: %d %s", rec.Code, rec.Body.String())
	}
	var sResp struct {
		User struct {
			VoiceReply bool `json:"voice_reply"`
		} `json:"user"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sResp)
	if !sResp.User.VoiceReply {
		t.Fatal("expected voice_reply=true")
	}

	// Dictation: start -> submit exact -> replay blocked.
	dRec := serve(t, h, http.MethodGet, "/api/v1/practice/dictation", nil, nil)
	if dRec.Code != http.StatusOK {
		t.Fatalf("GET dictation: %d %s", dRec.Code, dRec.Body.String())
	}
	var dResp struct {
		Items []struct {
			ID string `json:"id"`
			Ru string `json:"ru"`
		} `json:"items"`
	}
	_ = json.Unmarshal(dRec.Body.Bytes(), &dResp)
	if len(dResp.Items) != bot.PracticeSessionSize {
		t.Fatalf("expected %d dictation items, got %d", bot.PracticeSessionSize, len(dResp.Items))
	}
	answers := make([]map[string]any, 0, len(dResp.Items))
	for _, it := range dResp.Items {
		answers = append(answers, map[string]any{"id": it.ID, "text": it.Ru})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/practice/dictation/submit", map[string]any{"answers": answers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit dictation: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score     int `json:"score"`
		XPAwarded int `json:"xp_awarded"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.Score != len(dResp.Items) || subResp.XPAwarded != len(dResp.Items)*bot.PracticeXPPerCorrect {
		t.Fatalf("unexpected dictation score/xp: %+v", subResp)
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/practice/dictation/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay dictation: expected 409, got %d", rec.Code)
	}
}

func TestDialogueAudioDisabledReturns503(t *testing.T) {
	srv := setupTestServer(t, true)
	rec := serve(t, srv.Handler(), http.MethodGet, "/api/v1/lessons/a1_01/dialogue-audio", nil, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when TTS disabled, got %d %s", rec.Code, rec.Body.String())
	}
}
