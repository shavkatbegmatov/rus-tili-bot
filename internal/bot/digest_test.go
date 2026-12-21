package bot

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

func TestWeeklyDigestAndAdminBroadcastGuard(t *testing.T) {
	var mu sync.Mutex
	var sentTexts []string

	tgMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if txt, ok := body["text"].(string); ok {
			mu.Lock()
			sentTexts = append(sentTexts, txt)
			mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer tgMock.Close()

	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	cat, err := curriculum.Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	gemini := ai.NewClient("", "", "", "")
	tts, _ := ai.NewTTSCache(t.TempDir(), gemini)
	tgClient := telegram.NewClient("test-token")
	tgClient.SetBaseURL(tgMock.URL)

	router := NewRouter(tgClient, store, cat, gemini, tts, "https://rusbot.example.com", 40, 2, slog.Default())
	router.SetAdmins([]int64{999})
	router.SetBotUsername("rusedu_test_bot")
	ctx := t.Context()

	// Seed active user on Sunday 19:30 Tashkent time.
	sunday := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC) // 19:30 UZT, Sunday
	_, _ = store.UpsertUser(ctx, 101, "ali", "Ali")
	_, _ = store.AddXPAndUpdateStreak(ctx, 101, 40, 5, 1, sunday)

	// Non-Sunday should send 0 digests.
	saturday := sunday.Add(-24 * time.Hour)
	if run := router.SendWeeklyDigests(ctx, saturday); run.Sent != 0 {
		t.Fatalf("expected 0 digests on Saturday, got %d", run.Sent)
	}
	// Sunday 19:30 sends 1 digest.
	if run := router.SendWeeklyDigests(ctx, sunday); run.Sent != 1 {
		t.Fatalf("expected 1 digest on Sunday, got %+v", run)
	}
	// Second run in the same week sends 0 digests.
	if run := router.SendWeeklyDigests(ctx, sunday.Add(5*time.Minute)); run.Sent != 0 {
		t.Fatalf("expected 0 duplicate digests, got %+v", run)
	}

	// Non-admin /broadcast must be treated as unknown command.
	mu.Lock()
	sentTexts = nil
	mu.Unlock()
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 10,
		Message: &telegram.Message{
			MessageID: 10,
			From:      &telegram.User{ID: 101, FirstName: "Ali"},
			Chat:      telegram.Chat{ID: 101, Type: "private"},
			Text:      "/broadcast Salom hammaga",
		},
	})
	mu.Lock()
	if len(sentTexts) == 0 || !strings.Contains(sentTexts[0], "Noma'lum buyruq") {
		t.Fatalf("expected non-admin /broadcast rejected, got %v", sentTexts)
	}
	sentTexts = nil
	mu.Unlock()

	// Admin /broadcast shows preview with confirmation buttons.
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 11,
		Message: &telegram.Message{
			MessageID: 11,
			From:      &telegram.User{ID: 999, FirstName: "Admin"},
			Chat:      telegram.Chat{ID: 999, Type: "private"},
			Text:      "/broadcast Yangi dars qo‘shildi!",
		},
	})
	mu.Lock()
	if len(sentTexts) == 0 || !strings.Contains(sentTexts[0], "Xabar ko‘rinishi") {
		t.Fatalf("expected admin broadcast preview, got %v", sentTexts)
	}
	mu.Unlock()

	// Extended /stats formatting includes B2, stories, and TTS cache.
	st, err := store.GetBotStats(ctx, sunday, 40)
	if err != nil {
		t.Fatalf("get bot stats: %v", err)
	}
	statsText := formatStatsWithCache(st, sunday, 12, 5*1024*1024)
	for _, want := range []string{"B2", "Hikoyalar", "TTS kesh"} {
		if !strings.Contains(statsText, want) {
			t.Fatalf("expected stats output to contain %q, got:\n%s", want, statsText)
		}
	}
}
