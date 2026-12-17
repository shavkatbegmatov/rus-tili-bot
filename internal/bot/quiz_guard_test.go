package bot

import (
	"encoding/json"
	"fmt"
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

func TestQuizXP(t *testing.T) {
	cases := []struct {
		name          string
		quizType      string
		score         int
		placementDone bool
		dailyToday    int
		want          int
	}{
		{"first placement", "placement", 10, false, 0, 30 + 10*5},
		{"placement retake", "placement", 12, true, 0, 0},
		{"daily within cap", "daily", 4, true, MaxRewardedDailyQuizzes - 1, 4*10 + 15},
		{"daily over cap", "daily", 5, true, MaxRewardedDailyQuizzes, 0},
	}
	for _, c := range cases {
		if got := QuizXP(c.quizType, c.score, c.placementDone, c.dailyToday); got != c.want {
			t.Errorf("%s: QuizXP=%d, want %d", c.name, got, c.want)
		}
	}
}

type guardFixture struct {
	router *Router
	store  *db.Store
	user   *telegram.User
	chat   telegram.Chat

	mu    sync.Mutex
	texts []string
}

func newGuardFixture(t *testing.T) *guardFixture {
	t.Helper()
	f := &guardFixture{
		user: &telegram.User{ID: 555, FirstName: "Test"},
		chat: telegram.Chat{ID: 555, Type: "private"},
	}
	tgMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if txt, ok := body["text"].(string); ok {
			f.mu.Lock()
			f.texts = append(f.texts, txt)
			f.mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	t.Cleanup(tgMock.Close)

	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cat, err := curriculum.Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	gemini := ai.NewClient("", "", "", "")
	tts, _ := ai.NewTTSCache(t.TempDir(), gemini)
	tg := telegram.NewClient("test-token")
	tg.SetBaseURL(tgMock.URL)

	f.store = store
	f.router = NewRouter(tg, store, cat, gemini, tts, "", 40, 1, slog.Default())
	return f
}

func (f *guardFixture) command(t *testing.T, text string) {
	t.Helper()
	f.router.HandleUpdate(t.Context(), telegram.Update{
		Message: &telegram.Message{MessageID: 1, From: f.user, Chat: f.chat, Text: text},
	})
}

func (f *guardFixture) callback(t *testing.T, data string) {
	t.Helper()
	f.router.HandleUpdate(t.Context(), telegram.Update{
		CallbackQuery: &telegram.CallbackQuery{ID: "cb", From: *f.user, Message: &telegram.Message{MessageID: 9, Chat: f.chat}, Data: data},
	})
}

func (f *guardFixture) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.texts, "\n---\n")
}

func TestQuizAnswerAndFinishCountOnce(t *testing.T) {
	f := newGuardFixture(t)
	ctx := t.Context()

	f.command(t, "/quiz")
	raw, err := f.store.GetQuizSession(ctx, f.user.ID)
	if err != nil || raw == "" {
		t.Fatalf("expected active quiz session: %v", err)
	}
	var sess activeQuizSession
	_ = json.Unmarshal([]byte(raw), &sess)

	// Answer every question correctly; question 0 is tapped twice.
	for i, id := range sess.QuestionIDs {
		data := fmt.Sprintf("quiz:ans:%d:%d", i, f.router.catalog.QuizByID[id].CorrectIndex)
		f.callback(t, data)
		if i == 0 {
			f.callback(t, data)
		}
	}
	if !strings.Contains(f.sent(), "allaqachon javoblangan") {
		t.Fatalf("second tap on the same question must be rejected, sent: %s", f.sent())
	}

	raw, _ = f.store.GetQuizSession(ctx, f.user.ID)
	_ = json.Unmarshal([]byte(raw), &sess)
	if sess.Score != len(sess.QuestionIDs) || sess.Index != len(sess.QuestionIDs) {
		t.Fatalf("double tap must not change score/index: %+v", sess)
	}

	// Two workers that both read the finished session before either deleted it.
	u, _ := f.store.GetUser(ctx, f.user.ID)
	f.router.finishQuiz(ctx, f.chat.ID, 9, u, sess)
	f.router.finishQuiz(ctx, f.chat.ID, 9, u, sess)

	attempts, _ := f.store.GetRecentQuizAttempts(ctx, f.user.ID, 10)
	if len(attempts) != 1 {
		t.Fatalf("quiz must be recorded once, got %d attempts", len(attempts))
	}
	if u, _ := f.store.GetUser(ctx, f.user.ID); u.XP != len(sess.QuestionIDs)*10+15 {
		t.Fatalf("expected XP for one quiz, got %d", u.XP)
	}
}

func TestSRSRateAwardsOncePerDueCard(t *testing.T) {
	f := newGuardFixture(t)
	ctx := t.Context()

	f.command(t, "/words") // enrolls 10 words, all due now
	due, err := f.store.GetDueCards(ctx, f.user.ID, time.Now(), 1)
	if err != nil || len(due) == 0 {
		t.Fatalf("expected a due card: %v", err)
	}
	data := "srs:rate:" + due[0].WordID + ":4"
	f.callback(t, data)
	f.callback(t, data) // old message button pressed again

	u, _ := f.store.GetUser(ctx, f.user.ID)
	if u.XP != 5 {
		t.Fatalf("expected 5 XP for one review, got %d", u.XP)
	}
	if !strings.Contains(f.sent(), "allaqachon takrorlangan") {
		t.Fatalf("expected repeat-review notice, sent: %s", f.sent())
	}
}
