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

func TestBotRouterCommandsAndCallbacks(t *testing.T) {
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
	ctx := t.Context()

	user := &telegram.User{ID: 777, FirstName: "Sardor", Username: "sardor"}
	chat := telegram.Chat{ID: 777, Type: "private"}

	// /start
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 1,
		Message:  &telegram.Message{MessageID: 1, From: user, Chat: chat, Text: "/start"},
	})
	// /lessons
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 2,
		Message:  &telegram.Message{MessageID: 2, From: user, Chat: chat, Text: "/lessons"},
	})
	// /words
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 3,
		Message:  &telegram.Message{MessageID: 3, From: user, Chat: chat, Text: "/words"},
	})
	// /quiz
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 4,
		Message:  &telegram.Message{MessageID: 4, From: user, Chat: chat, Text: "/quiz"},
	})
	// Callback: answer question 0 option 1
	router.HandleUpdate(ctx, telegram.Update{
		UpdateID: 5,
		CallbackQuery: &telegram.CallbackQuery{
			ID:      "cb1",
			From:    *user,
			Message: &telegram.Message{MessageID: 10, Chat: chat},
			Data:    "quiz:ans:0:1",
		},
	})

	mu.Lock()
	joined := strings.Join(sentTexts, "\n---\n")
	mu.Unlock()

	if !strings.Contains(joined, "Rus Tili Akademiyasi") {
		t.Fatalf("expected /start welcome text, got: %s", joined)
	}
	if !strings.Contains(joined, "Rus tili darslari") {
		t.Fatalf("expected /lessons output, got: %s", joined)
	}
	if !strings.Contains(joined, "So‘z kartochkasi") {
		t.Fatalf("expected /words flashcard output, got: %s", joined)
	}
	if !strings.Contains(joined, "Kunlik test") {
		t.Fatalf("expected /quiz output, got: %s", joined)
	}
	if !strings.Contains(joined, "Izoh:") {
		t.Fatalf("expected quiz answer explanation after callback, got: %s", joined)
	}
}

func TestExtractRussianForTTS(t *testing.T) {
	mixed := "**Привет!** Меня зовут Анна.\n🇺🇿 Salom! Mening ismim Anna.\nКак тебя зовут?\n🇺🇿 Isming nima?"
	got := ai.ExtractRussianForTTS(mixed)
	if strings.Contains(got, "Salom") || strings.Contains(got, "Isming") {
		t.Fatalf("expected Uzbek lines stripped, got %q", got)
	}
	if !strings.Contains(got, "Привет! Меня зовут Анна.") || !strings.Contains(got, "Как тебя зовут?") {
		t.Fatalf("expected Russian lines preserved, got %q", got)
	}
}
