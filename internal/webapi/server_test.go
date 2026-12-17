package webapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

func setupTestServer(t *testing.T, devMode bool) *Server {
	t.Helper()
	return newTestServer(t, devMode, "wh-secret", ai.NewClient("", "", "", ""))
}

func newTestServer(t *testing.T, devMode bool, webhookSecret string, gemini *ai.Client) *Server {
	t.Helper()
	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cat, err := curriculum.Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	tts, err := ai.NewTTSCache(t.TempDir(), gemini)
	if err != nil {
		t.Fatalf("tts cache: %v", err)
	}
	return NewServer(":0", "test-token", webhookSecret, devMode, 40, store, cat, gemini, tts, nil, slog.Default())
}

func TestAuthEnforcementAndMiniAppFlows(t *testing.T) {
	// 1. Strict auth when DEV_MODE=false.
	prodSrv := setupTestServer(t, false)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec := httptest.NewRecorder()
	prodSrv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without initData when DEV_MODE=false, got %d", rec.Code)
	}

	// 2. Full flow in DEV_MODE=true.
	devSrv := setupTestServer(t, true)
	h := devSrv.Handler()

	// Healthcheck and version endpoint.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"version":"dev"`)) {
		t.Fatalf("expected 200 and version on /healthz, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"version":"dev"`)) {
		t.Fatalf("expected 200 and version on /api/version, got %d: %s", rec.Code, rec.Body.String())
	}

	// Static Mini App HTML.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Rus Tili Akademiyasi")) {
		t.Fatalf("expected Mini App HTML on /, got %d", rec.Code)
	}

	// /api/v1/me for brand-new user must return [] (not null) for completed_lessons
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/me, got %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"completed_lessons":[]`)) {
		t.Fatalf("expected empty completed_lessons array [], got: %s", rec.Body.String())
	}

	// /api/v1/ai/history for new user must return [] (not null) for messages
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ai/history?mode=chat", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/ai/history, got %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"messages":[]`)) {
		t.Fatalf("expected empty messages array [], got: %s", rec.Body.String())
	}

	// Complete lesson a1_01
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/lessons/a1_01/complete", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("complete lesson failed: %d %s", rec.Code, rec.Body.String())
	}

	// Fetch SRS due & submit review
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/srs/due?level=A1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("srs due failed: %d", rec.Code)
	}
	var srsResp struct {
		Cards []struct {
			Word struct {
				ID string `json:"id"`
			} `json:"word"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &srsResp); err != nil || len(srsResp.Cards) == 0 {
		t.Fatalf("expected non-empty due cards: %v", err)
	}

	reviewBody, _ := json.Marshal(map[string]any{"word_id": srsResp.Cards[0].Word.ID, "rating": 3})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/srs/review", bytes.NewReader(reviewBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("srs review failed: %d %s", rec.Code, rec.Body.String())
	}

	// Placement quiz get & submit
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/quiz/placement", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get placement failed: %d", rec.Code)
	}
	var plResp struct {
		Questions []struct {
			ID string `json:"id"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &plResp)
	if len(plResp.Questions) != 12 {
		t.Fatalf("expected 12 placement questions, got %d", len(plResp.Questions))
	}

	answers := make([]map[string]any, 0, len(plResp.Questions))
	for _, q := range plResp.Questions {
		answers = append(answers, map[string]any{"question_id": q.ID, "selected_index": 1})
	}
	subBytes, _ := json.Marshal(map[string]any{"answers": answers})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/quiz/placement/submit", bytes.NewReader(subBytes)))
	if rec.Code != http.StatusOK {
		t.Fatalf("submit placement failed: %d %s", rec.Code, rec.Body.String())
	}

	// TTS fallback returns 503 for a curriculum phrase when Gemini API key is disabled.
	phrase := devSrv.catalog.AllVocab[0].Ru
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tts?text="+url.QueryEscape(phrase), nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on /api/v1/tts when disabled, got %d", rec.Code)
	}
}

func TestListenFailsOnBusyPortAndServesOtherwise(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()

	srv := setupTestServer(t, true)
	srv.addr = busy.Addr().String()
	if err := srv.Listen(); err == nil {
		t.Fatal("Listen must fail while the port is taken")
	}

	srv.addr = "127.0.0.1:0"
	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen on a free port: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Start() }()

	resp, err := http.Get("http://" + srv.listener.Addr().String() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz: %d", resp.StatusCode)
	}

	if err := srv.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Start after Shutdown must return nil, got %v", err)
	}
}
