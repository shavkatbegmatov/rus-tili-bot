package webapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
)

// devUserID is the demo user withAuth injects when DEV_MODE=true and no initData is sent.
const devUserID int64 = 100001

func serve(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

type quizResp struct {
	Questions []struct {
		ID string `json:"id"`
	} `json:"questions"`
}

type gradeResp struct {
	Score     int    `json:"score"`
	Total     int    `json:"total"`
	XPAwarded int    `json:"xp_awarded"`
	XPNote    string `json:"xp_note"`
}

// correctAnswers builds a submission answering every issued question correctly.
func correctAnswers(s *Server, q quizResp) map[string]any {
	answers := make([]map[string]any, 0, len(q.Questions))
	for _, qq := range q.Questions {
		answers = append(answers, map[string]any{"question_id": qq.ID, "selected_index": s.catalog.QuizByID[qq.ID].CorrectIndex})
	}
	return map[string]any{"answers": answers}
}

func TestWebhookRequiresSecret(t *testing.T) {
	srv := setupTestServer(t, false) // webhook secret "wh-secret"
	h := srv.Handler()
	upd := `{"update_id":1}`

	if rec := serve(t, h, http.MethodPost, "/telegram/webhook", upd, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("missing secret header: expected 403, got %d", rec.Code)
	}
	wrong := map[string]string{"X-Telegram-Bot-Api-Secret-Token": "guess"}
	if rec := serve(t, h, http.MethodPost, "/telegram/webhook", upd, wrong); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong secret: expected 403, got %d", rec.Code)
	}
	right := map[string]string{"X-Telegram-Bot-Api-Secret-Token": "wh-secret"}
	if rec := serve(t, h, http.MethodPost, "/telegram/webhook", upd, right); rec.Code != http.StatusOK {
		t.Fatalf("correct secret: expected 200, got %d", rec.Code)
	}

	// Polling mode (no secret): the endpoint must be closed for everyone.
	polling := newTestServer(t, false, "", ai.NewClient("", "", "", ""))
	if rec := serve(t, polling.Handler(), http.MethodPost, "/telegram/webhook", upd, map[string]string{"X-Telegram-Bot-Api-Secret-Token": ""}); rec.Code != http.StatusNotFound {
		t.Fatalf("polling mode: expected 404, got %d", rec.Code)
	}
}

func TestQuizGradedOnlyAgainstIssuedSession(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	firstID := srv.catalog.AllQuizzes[0].ID
	forged := map[string]any{"answers": []map[string]any{{"question_id": firstID, "selected_index": 0}}}
	if rec := serve(t, h, http.MethodPost, "/api/v1/quiz/daily/submit", forged, nil); rec.Code != http.StatusConflict {
		t.Fatalf("submit without issued quiz: expected 409, got %d %s", rec.Code, rec.Body.String())
	}

	quiz := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/daily?level=A1", nil, nil))
	if len(quiz.Questions) != 5 {
		t.Fatalf("expected 5 daily questions, got %d", len(quiz.Questions))
	}

	// 200 copies of one correct answer plus an answer to a question that was never issued.
	q0 := srv.catalog.QuizByID[quiz.Questions[0].ID]
	answers := make([]map[string]any, 0, 201)
	for i := 0; i < 200; i++ {
		answers = append(answers, map[string]any{"question_id": q0.ID, "selected_index": q0.CorrectIndex})
	}
	issued := make(map[string]bool, len(quiz.Questions))
	for _, q := range quiz.Questions {
		issued[q.ID] = true
	}
	for _, q := range srv.catalog.AllQuizzes {
		if !issued[q.ID] {
			answers = append(answers, map[string]any{"question_id": q.ID, "selected_index": q.CorrectIndex})
			break
		}
	}
	rec := serve(t, h, http.MethodPost, "/api/v1/quiz/daily/submit", map[string]any{"answers": answers}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	got := decode[gradeResp](t, rec)
	if got.Score != 1 || got.Total != 5 || got.XPAwarded != 1*10+15 {
		t.Fatalf("duplicates must count once: got score=%d total=%d xp=%d", got.Score, got.Total, got.XPAwarded)
	}

	// The session is consumed: replaying the same submission is rejected.
	if rec := serve(t, h, http.MethodPost, "/api/v1/quiz/daily/submit", map[string]any{"answers": answers}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("replay: expected 409, got %d", rec.Code)
	}
}

func TestQuizXPRules(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	// Placement pays only the first time.
	for i, wantXP := range []int{30 + 12*5, 0} {
		q := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/placement", nil, nil))
		got := decode[gradeResp](t, serve(t, h, http.MethodPost, "/api/v1/quiz/placement/submit", correctAnswers(srv, q), nil))
		if got.XPAwarded != wantXP {
			t.Fatalf("placement #%d: expected %d XP, got %d", i+1, wantXP, got.XPAwarded)
		}
		if wantXP == 0 && got.XPNote == "" {
			t.Fatal("zero-XP result must explain why")
		}
	}

	// Daily quizzes pay up to MaxRewardedDailyQuizzes per day (placement attempts do not count).
	for i := 1; i <= bot.MaxRewardedDailyQuizzes+1; i++ {
		q := decode[quizResp](t, serve(t, h, http.MethodGet, "/api/v1/quiz/daily", nil, nil))
		got := decode[gradeResp](t, serve(t, h, http.MethodPost, "/api/v1/quiz/daily/submit", correctAnswers(srv, q), nil))
		want := 5*10 + 15
		if i > bot.MaxRewardedDailyQuizzes {
			want = 0
		}
		if got.XPAwarded != want {
			t.Fatalf("daily quiz #%d: expected %d XP, got %d", i, want, got.XPAwarded)
		}
	}
}

func TestSRSReviewOnlyForDueCards(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	due := decode[struct {
		Cards []struct {
			Word struct {
				ID string `json:"id"`
			} `json:"word"`
		} `json:"cards"`
	}](t, serve(t, h, http.MethodGet, "/api/v1/srs/due?level=A1", nil, nil))
	if len(due.Cards) == 0 {
		t.Fatal("expected due cards")
	}
	wordID := due.Cards[0].Word.ID

	review := map[string]any{"word_id": wordID, "rating": 4}
	rec := serve(t, h, http.MethodPost, "/api/v1/srs/review", review, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("first review: %d %s", rec.Code, rec.Body.String())
	}
	if got := decode[struct {
		XPAwarded int `json:"xp_awarded"`
	}](t, rec).XPAwarded; got != 5 {
		t.Fatalf("first review: xp_awarded=%d, want 5", got)
	}
	xpAfterFirst := decode[struct {
		User struct {
			XP int `json:"xp"`
		} `json:"user"`
	}](t, serve(t, h, http.MethodGet, "/api/v1/me", nil, nil)).User.XP

	// Same card again (now scheduled days ahead) and a word that was never enrolled.
	if rec := serve(t, h, http.MethodPost, "/api/v1/srs/review", review, nil); rec.Code != http.StatusConflict {
		t.Fatalf("repeat review: expected 409, got %d", rec.Code)
	}
	notEnrolled := srv.catalog.VocabByLevel["B1"][len(srv.catalog.VocabByLevel["B1"])-1].ID
	if rec := serve(t, h, http.MethodPost, "/api/v1/srs/review", map[string]any{"word_id": notEnrolled, "rating": 4}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("not enrolled: expected 409, got %d", rec.Code)
	}

	xpNow := decode[struct {
		User struct {
			XP int `json:"xp"`
		} `json:"user"`
	}](t, serve(t, h, http.MethodGet, "/api/v1/me", nil, nil)).User.XP
	if xpNow != xpAfterFirst {
		t.Fatalf("rejected reviews must not award XP: %d -> %d", xpAfterFirst, xpNow)
	}
}

func TestTTSAllowlist(t *testing.T) {
	srv := setupTestServer(t, true) // TTS disabled: allowed text -> 503, refused text -> 403
	h := srv.Handler()
	tts := func(text string) int {
		return serve(t, h, http.MethodGet, "/api/v1/tts?text="+url.QueryEscape(text), nil, nil).Code
	}

	if code := tts(srv.catalog.AllVocab[0].Ru); code != http.StatusServiceUnavailable {
		t.Fatalf("curriculum phrase: expected 503 (allowed, TTS off), got %d", code)
	}
	if code := tts("Произвольный длинный текст, которого нет в уроках"); code != http.StatusForbidden {
		t.Fatalf("arbitrary text: expected 403, got %d", code)
	}

	reply := "Привет! Как у тебя дела?\nSalom! Ishlaring qalay?"
	if err := srv.store.AddAIMessage(t.Context(), devUserID, "chat", "model", reply); err != nil {
		t.Fatalf("AddAIMessage: %v", err)
	}
	if code := tts(reply); code != http.StatusServiceUnavailable {
		t.Fatalf("user's own AI reply: expected 503 (allowed, TTS off), got %d", code)
	}
}

func TestLeaderboardHidesTelegramIdentity(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()
	if _, err := srv.store.UpsertUser(t.Context(), 424242, "secret_handle", "Ali"); err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}

	rec := serve(t, h, http.MethodGet, "/api/v1/leaderboard", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("leaderboard: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, leak := range []string{"telegram_id", "username", "424242", "secret_handle"} {
		if strings.Contains(body, leak) {
			t.Fatalf("leaderboard must not expose %q: %s", leak, body)
		}
	}
	if !strings.Contains(body, `"first_name":"Ali"`) {
		t.Fatalf("leaderboard should still show first names: %s", body)
	}
}

func TestAIChatRefundsQuotaOnFailure(t *testing.T) {
	var fail atomic.Bool
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"bad request","status":"INVALID_ARGUMENT"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Привет!"}]}}]}`))
	}))
	defer gem.Close()

	client := ai.NewClient("test-key", "gemini-3.5-flash-lite", "", "")
	client.SetBaseURL(gem.URL)
	srv := newTestServer(t, true, "", client)
	h := srv.Handler()

	remaining := func() int {
		return decode[struct {
			AIRemaining int `json:"ai_remaining"`
		}](t, serve(t, h, http.MethodGet, "/api/v1/me", nil, nil)).AIRemaining
	}

	fail.Store(true)
	rec := serve(t, h, http.MethodPost, "/api/v1/ai/chat", map[string]any{"mode": "chat", "message": "Привет"}, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on gemini failure, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "bad request") {
		t.Fatalf("raw gemini error leaked to client: %s", rec.Body.String())
	}
	if got := remaining(); got != 40 {
		t.Fatalf("failed call must be refunded: remaining=%d", got)
	}

	fail.Store(false)
	if rec := serve(t, h, http.MethodPost, "/api/v1/ai/chat", map[string]any{"mode": "chat", "message": "Привет"}, nil); rec.Code != http.StatusOK {
		t.Fatalf("successful chat: %d %s", rec.Code, rec.Body.String())
	}
	if got := remaining(); got != 39 {
		t.Fatalf("successful call must use one request: remaining=%d", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	for _, path := range []string{"/", "/app.js", "/api/v1/me", "/healthz"} {
		rec := serve(t, h, http.MethodGet, path, nil, nil)
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self' https://telegram.org/js/telegram-web-app.js", "object-src 'none'", "frame-ancestors 'self' https://*.telegram.org"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if strings.Contains(csp, "'unsafe-eval'") || strings.Contains(strings.SplitN(csp, "style-src", 2)[0], "'unsafe-inline'") {
			t.Fatalf("%s: scripts must not allow inline or eval: %q", path, csp)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("%s: X-Content-Type-Options=%q", path, got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("%s: Referrer-Policy=%q", path, got)
		}
	}
}
