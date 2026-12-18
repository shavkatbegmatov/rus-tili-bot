package webapi

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func captureLogs(s *Server) *bytes.Buffer {
	var buf bytes.Buffer
	s.logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return &buf
}

func TestAPIFailuresAreLoggedAsErrors(t *testing.T) {
	s := setupTestServer(t, true)
	logs := captureLogs(s)
	_ = s.store.Close() // every query now fails

	rec := serve(t, s.Handler(), http.MethodGet, "/api/v1/me", nil, nil)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "failed to load user") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	out := logs.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, `msg="api request failed"`) ||
		!strings.Contains(out, `route="GET /api/v1/me"`) || !strings.Contains(out, "database is closed") {
		t.Fatalf("log: %s", out)
	}
	if strings.Contains(rec.Body.String(), "database is closed") {
		t.Fatalf("internal error leaked to the client: %s", rec.Body.String())
	}
}

func TestAbandonedRequestIsOnlyAWarning(t *testing.T) {
	s := setupTestServer(t, true)
	logs := captureLogs(s)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	s.serverError(httptest.NewRecorder(), req, "failed to load user", fmt.Errorf("query: %w", context.Canceled))
	if out := logs.String(); !strings.Contains(out, "level=WARN") || strings.Contains(out, "level=ERROR") {
		t.Fatalf("log: %s", out)
	}
}

func TestHandlerPanicBecomes500AndErrorLog(t *testing.T) {
	s := setupTestServer(t, true)
	logs := captureLogs(s)
	h := withSecurityHeaders(s.withRecover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	rec := serve(t, h, http.MethodGet, "/api/v1/lessons/x", nil, nil)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	out := logs.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, `msg="panic in http handler"`) ||
		!strings.Contains(out, "recover=boom") || !strings.Contains(out, "path=/api/v1/lessons/x") {
		t.Fatalf("log: %s", out)
	}

	abort := s.withRecover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Fatalf("ErrAbortHandler must pass through, got %v", rec)
		}
	}()
	serve(t, abort, http.MethodGet, "/", nil, nil)
}
