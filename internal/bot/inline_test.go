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

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

func TestInlineQueryAndWordCommand(t *testing.T) {
	var mu sync.Mutex
	var inlinePayload string
	var sentTexts []string

	tgMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/answerInlineQuery") {
			mu.Lock()
			inlinePayload = string(raw)
			mu.Unlock()
		} else {
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if txt, ok := body["text"].(string); ok {
				mu.Lock()
				sentTexts = append(sentTexts, txt)
				mu.Unlock()
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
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
	router.SetBotUsername("rusedu_test_bot")
	ctx := t.Context()

	// Empty inline query returns A1 starter dictionary words.
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 1,
		InlineQuery: &telegram.InlineQuery{
			ID:    "iq_1",
			From:  telegram.User{ID: 55, FirstName: "Ali"},
			Query: "",
		},
	})
	mu.Lock()
	if !strings.Contains(inlinePayload, `"type":"article"`) {
		t.Fatalf("expected article results, got %s", inlinePayload)
	}
	mu.Unlock()

	// /word command uses shared word_analyses cache cleanly even with Gemini disabled.
	_ = store.SaveWordAnalysis(ctx, "привет", "приве́т — salom (norasmiy)")
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 2,
		Message: &telegram.Message{
			MessageID: 2,
			From:      &telegram.User{ID: 55, FirstName: "Ali"},
			Chat:      telegram.Chat{ID: 55, Type: "private"},
			Text:      "/word привет",
		},
	})
	mu.Lock()
	if len(sentTexts) == 0 || !strings.Contains(sentTexts[0], "salom") {
		t.Fatalf("expected cached /word reply, got %v", sentTexts)
	}
	mu.Unlock()
}
