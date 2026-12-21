package webapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
)

func TestListeningAndBuilderFlows(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// Listening: start -> submit -> replay blocked.
	lRec := serve(t, h, http.MethodGet, "/api/v1/practice/listening", nil, nil)
	if lRec.Code != http.StatusOK {
		t.Fatalf("GET listening: %d %s", lRec.Code, lRec.Body.String())
	}
	var lResp struct {
		Items []struct {
			ID      string   `json:"id"`
			Options []string `json:"options"`
		} `json:"items"`
	}
	if err := json.Unmarshal(lRec.Body.Bytes(), &lResp); err != nil {
		t.Fatalf("decode listening: %v", err)
	}
	if len(lResp.Items) != bot.PracticeSessionSize {
		t.Fatalf("expected %d listening items, got %d", bot.PracticeSessionSize, len(lResp.Items))
	}
	answers := make([]map[string]any, 0, len(lResp.Items))
	for _, it := range lResp.Items {
		answers = append(answers, map[string]any{"id": it.ID, "selected_index": 0})
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/practice/listening/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusOK {
		t.Fatalf("submit listening: %d %s", rec.Code, rec.Body.String())
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/practice/listening/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay listening: expected 409, got %d", rec.Code)
	}

	// Builder: start -> submit correct answers.
	bRec := serve(t, h, http.MethodGet, "/api/v1/practice/builder", nil, nil)
	if bRec.Code != http.StatusOK {
		t.Fatalf("GET builder: %d %s", bRec.Code, bRec.Body.String())
	}
	var bResp struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(bRec.Body.Bytes(), &bResp)
	bAnswers := make([]map[string]any, 0, len(bResp.Items))
	for _, it := range bResp.Items {
		full, _ := srv.catalog.BuilderByID(it.ID)
		bAnswers = append(bAnswers, map[string]any{"id": it.ID, "sentence": full.Ru})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/practice/builder/submit", map[string]any{"answers": bAnswers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit builder: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score     int `json:"score"`
		XPAwarded int `json:"xp_awarded"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.Score != len(bResp.Items) || subResp.XPAwarded != len(bResp.Items)*bot.PracticeXPPerCorrect {
		t.Fatalf("unexpected builder score/xp: %+v", subResp)
	}
}

func TestQuizMistakesRecordedAndCleared(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	q := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/daily?level=A1", nil, nil))
	answers := make([]map[string]any, 0, len(q.Questions))
	wrongID := q.Questions[0].ID
	for _, qq := range q.Questions {
		full := srv.catalog.QuizByID[qq.ID]
		sel := full.CorrectIndex
		if qq.ID == wrongID {
			sel = (sel + 1) % len(full.Options)
		}
		answers = append(answers, map[string]any{"question_id": qq.ID, "selected_index": sel})
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/quiz/daily/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusOK {
		t.Fatalf("daily submit: %d", rec.Code)
	}

	m := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/mistakes", nil, nil))
	if len(m.Questions) != 1 || m.Questions[0].ID != wrongID {
		t.Fatalf("expected mistake %s, got %+v", wrongID, m.Questions)
	}
	// Fix it.
	if rec := serve(t, h, http.MethodPost, "/api/v1/quiz/mistakes/submit", correctAnswers(srv, m), nil); rec.Code != http.StatusOK {
		t.Fatalf("mistakes submit: %d", rec.Code)
	}
	m2 := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/mistakes", nil, nil))
	if len(m2.Questions) != 0 {
		t.Fatalf("expected 0 mistakes left, got %d", len(m2.Questions))
	}
}

func TestRolePlayAndChatAudioEndpoints(t *testing.T) {
	fakeGemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"🎤 Привет!\n\nПривет! Как дела?\n🇺🇿 Salom! Ishlar qanday?"}]}}]}`))
	}))
	defer fakeGemini.Close()
	gemini := ai.NewClient("test-key", "gemini-3.5-flash-lite", "", "")
	gemini.SetBaseURL(fakeGemini.URL)
	srv := newTestServer(t, true, "wh-secret", gemini)
	h := srv.Handler()

	sendAudio := func(path string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("audio", "voice.wav")
		_, _ = fw.Write([]byte("RIFFfakewav"))
		_ = mw.WriteField("mime_type", "audio/wav")
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, path, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := sendAudio("/api/v1/ai/chat/audio"); rec.Code != http.StatusOK {
		t.Fatalf("chat audio: %d %s", rec.Code, rec.Body.String())
	}
	if rec := serve(t, h, http.MethodPost, "/api/v1/roleplay/rp_cafe/start", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("start rp_cafe: %d", rec.Code)
	}
	rec := sendAudio("/api/v1/roleplay/rp_cafe/audio")
	if rec.Code != http.StatusOK {
		t.Fatalf("roleplay audio: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Transcript string `json:"transcript"`
		TurnsUsed  int    `json:"turns_used"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Transcript != "Привет!" || resp.TurnsUsed != 1 {
		t.Fatalf("unexpected roleplay audio response: %+v", resp)
	}
}
