package bot

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

type tgCall struct {
	Method string
	ChatID int64
	Text   string
	Raw    string
}

// fakeTelegram records Bot API calls; chats listed in blocked answer 403 like a blocked bot.
type fakeTelegram struct {
	mu      sync.Mutex
	calls   []tgCall
	blocked map[int64]bool
}

func (f *fakeTelegram) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.calls = append(f.calls, tgCall{Method: path.Base(r.URL.Path), ChatID: body.ChatID, Text: body.Text, Raw: string(raw)})
	blocked := f.blocked[body.ChatID]
	f.mu.Unlock()
	if blocked {
		_, _ = w.Write([]byte(`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`))
		return
	}
	if strings.Contains(r.URL.Path, "/file/") {
		_, _ = w.Write([]byte("fake-ogg-bytes"))
		return
	}
	if path.Base(r.URL.Path) == "getFile" {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"file_id":"voice-1","file_path":"voice/voice-1.ogg"}}`))
		return
	}
	_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
}

func (f *fakeTelegram) take() []tgCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func newTestRouter(t *testing.T, fake *fakeTelegram) (*Router, *db.Store) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(srv.Close)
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
	tg.SetBaseURL(srv.URL)
	return NewRouter(tg, store, cat, gemini, tts, "https://rusbot.example.com", 40, 2, slog.Default()), store
}

func message(from int64, chatType, text string) telegram.Update {
	return telegram.Update{Message: &telegram.Message{
		MessageID: 1,
		From:      &telegram.User{ID: from, FirstName: "Sardor", Username: "sardor_secret"},
		Chat:      telegram.Chat{ID: from, Type: chatType},
		Text:      text,
	}}
}

func callback(from int64, data string) telegram.Update {
	return telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID:      "cb",
		From:    telegram.User{ID: from, FirstName: "Sardor"},
		Message: &telegram.Message{MessageID: 9, Chat: telegram.Chat{ID: from, Type: "private"}},
		Data:    data,
	}}
}

func TestSendDueRemindersDeliversOnceAndHandlesBlockedUsers(t *testing.T) {
	fake := &fakeTelegram{blocked: map[int64]bool{2: true}}
	router, store := newTestRouter(t, fake)
	ctx := t.Context()

	// SQLite stamps updated_at with the real clock; a run two hours later sees everyone as quiet.
	now := time.Now().Add(2 * time.Hour)
	hour := now.In(db.TashkentTZ).Hour()
	for _, id := range []int64{1, 2, 3} {
		if _, err := store.UpsertUser(ctx, id, "", fmt.Sprintf("User%d", id)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.AddXPAndUpdateStreak(ctx, id, 10, 0, 0, now.AddDate(0, 0, -1)); err != nil {
			t.Fatal(err)
		}
		reminderHour := hour
		if id == 3 {
			reminderHour = db.ReminderOff
		}
		if err := store.SetReminderHour(ctx, id, reminderHour); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.EnrollWords(ctx, 1, []string{"w_a1_01", "w_a1_02", "w_a1_03"}, 10, now.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}

	run := router.SendDueReminders(ctx, now)
	if run != (ReminderRun{Sent: 1, Blocked: 1}) {
		t.Fatalf("first run = %+v, want 1 sent and 1 blocked", run)
	}
	calls := fake.take()
	var toUser1 *tgCall
	for i, c := range calls {
		if c.ChatID == 3 {
			t.Fatalf("user with reminders off got a message")
		}
		if c.ChatID == 1 && c.Method == "sendMessage" {
			toUser1 = &calls[i]
		}
	}
	if toUser1 == nil {
		t.Fatalf("no reminder to user 1, calls: %+v", calls)
	}
	for _, want := range []string{"User1", "Streak: <b>1 kun</b>", "<b>2 kun</b>", "<b>3 ta</b> so‘z takrorlashni kutmoqda"} {
		if !strings.Contains(toUser1.Text, want) {
			t.Fatalf("reminder text lacks %q:\n%s", want, toUser1.Text)
		}
	}
	for _, want := range []string{`"menu:words"`, `"menu:quiz"`, `"rem:menu"`, `"web_app"`} {
		if !strings.Contains(toUser1.Raw, want) {
			t.Fatalf("reminder buttons lack %s: %s", want, toUser1.Raw)
		}
	}

	u2, _ := store.GetUser(ctx, 2)
	if !u2.BotBlocked {
		t.Fatalf("user 2 should be marked as having blocked the bot")
	}

	// The same hour again sends nothing: each user is reminded once a day.
	if run := router.SendDueReminders(ctx, now.Add(5*time.Minute)); run != (ReminderRun{}) {
		t.Fatalf("second run = %+v, want nothing", run)
	}
	if calls := fake.take(); len(calls) != 0 {
		t.Fatalf("second run made calls: %+v", calls)
	}

	// Writing to the bot again makes the user reachable.
	fake.mu.Lock()
	fake.blocked = nil
	fake.mu.Unlock()
	router.HandleUpdate(ctx, message(2, "private", "/start"))
	if u2, _ := store.GetUser(ctx, 2); u2.BotBlocked {
		t.Fatalf("user 2 should be reachable after writing to the bot")
	}
}

func TestReminderMessageVariants(t *testing.T) {
	router := &Router{}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, db.TashkentTZ)
	today, yesterday := db.LocalDateString(now), db.LocalDateString(now.AddDate(0, 0, -1))

	text, markup := router.reminderMessage(db.ReminderCandidate{FirstName: "<Ali>", LastActive: today, DailyGoalXP: 50, XPToday: 20}, now)
	if !strings.Contains(text, "&lt;Ali&gt;") || !strings.Contains(text, "<b>20 / 50 XP</b>") || !strings.Contains(text, "<b>30 XP</b> qoldi") {
		t.Fatalf("studied-today text: %s", text)
	}
	if markup.InlineKeyboard[0][0].CallbackData != "menu:lessons" || len(markup.InlineKeyboard) != 2 {
		t.Fatalf("without due cards and Mini App: %+v", markup.InlineKeyboard)
	}

	text, _ = router.reminderMessage(db.ReminderCandidate{FirstName: "Ali", LastActive: yesterday, StreakDays: 6, DailyGoalXP: 50}, now)
	if !strings.Contains(text, "<b>6 kun</b>") || !strings.Contains(text, "<b>7 kun</b> bo‘ladi") {
		t.Fatalf("streak text: %s", text)
	}

	text, _ = router.reminderMessage(db.ReminderCandidate{FirstName: "Ali", LastActive: "", DailyGoalXP: 50}, now)
	if !strings.Contains(text, "yangi streak") || strings.Contains(text, "so‘z takrorlashni") {
		t.Fatalf("fresh-start text: %s", text)
	}
}

func TestReminderSettingsCallbacks(t *testing.T) {
	fake := &fakeTelegram{}
	router, store := newTestRouter(t, fake)
	ctx := t.Context()

	router.HandleUpdate(ctx, message(7, "private", "/reminder"))
	calls := fake.take()
	if len(calls) == 0 || !strings.Contains(calls[0].Text, "Kunlik eslatma") || !strings.Contains(calls[0].Text, "20:00") ||
		!strings.Contains(calls[0].Raw, "✅ 20:00") || !strings.Contains(calls[0].Raw, `"rem:off"`) {
		t.Fatalf("/reminder: %+v", calls)
	}

	router.HandleUpdate(ctx, callback(7, "rem:set:21"))
	if u, _ := store.GetUser(ctx, 7); u.ReminderHour != 21 {
		t.Fatalf("hour after rem:set:21 = %d", u.ReminderHour)
	}
	calls = fake.take()
	if !hasCall(calls, "editMessageText", "21:00") || !hasCall(calls, "answerCallbackQuery", "21:00") {
		t.Fatalf("rem:set:21 calls: %+v", calls)
	}

	router.HandleUpdate(ctx, callback(7, "rem:set:99"))
	if u, _ := store.GetUser(ctx, 7); u.ReminderHour != 21 {
		t.Fatalf("invalid hour changed the setting to %d", u.ReminderHour)
	}
	if calls := fake.take(); !hasCall(calls, "answerCallbackQuery", "Noto‘g‘ri vaqt") {
		t.Fatalf("rem:set:99 calls: %+v", calls)
	}

	router.HandleUpdate(ctx, callback(7, "rem:off"))
	if u, _ := store.GetUser(ctx, 7); u.ReminderHour != db.ReminderOff {
		t.Fatalf("hour after rem:off = %d", u.ReminderHour)
	}
	calls = fake.take()
	if !hasCall(calls, "editMessageText", "o‘chirilgan") || hasCall(calls, "editMessageText", `"rem:off"`) {
		t.Fatalf("rem:off calls: %+v", calls)
	}

	router.HandleUpdate(ctx, message(7, "private", "/profile"))
	if calls := fake.take(); !hasCall(calls, "sendMessage", "Kunlik eslatma: <b>o‘chiq</b>") {
		t.Fatalf("/profile calls: %+v", calls)
	}
}

func TestStatsIsAdminOnly(t *testing.T) {
	fake := &fakeTelegram{}
	router, _ := newTestRouter(t, fake)
	router.SetAdmins([]int64{500})
	ctx := t.Context()

	router.HandleUpdate(ctx, message(501, "private", "/stats"))
	if calls := fake.take(); !hasCall(calls, "sendMessage", "Noma'lum buyruq") || hasCall(calls, "sendMessage", "statistikasi") {
		t.Fatalf("non-admin /stats: %+v", calls)
	}
	router.HandleUpdate(ctx, message(500, "group", "/stats"))
	if calls := fake.take(); hasCall(calls, "sendMessage", "statistikasi") {
		t.Fatalf("admin /stats in a group must not show stats: %+v", calls)
	}
	router.HandleUpdate(ctx, callback(501, "admin:stats"))
	if calls := fake.take(); hasCall(calls, "editMessageText", "statistikasi") || hasCall(calls, "sendMessage", "statistikasi") {
		t.Fatalf("non-admin refresh showed stats: %+v", calls)
	}

	router.HandleUpdate(ctx, message(500, "private", "/stats"))
	calls := fake.take()
	if !hasCall(calls, "sendMessage", "Bot statistikasi") || !hasCall(calls, "sendMessage", "O‘quvchilar: 2</b>") {
		t.Fatalf("admin /stats: %+v", calls)
	}
	for _, c := range calls {
		if strings.Contains(c.Text, "Sardor") || strings.Contains(c.Text, "sardor_secret") || strings.Contains(c.Text, "501") {
			t.Fatalf("stats must not identify users: %s", c.Text)
		}
	}
	router.HandleUpdate(ctx, callback(500, "admin:stats"))
	if calls := fake.take(); !hasCall(calls, "editMessageText", "Bot statistikasi") {
		t.Fatalf("admin refresh: %+v", calls)
	}
}

func hasCall(calls []tgCall, method, substr string) bool {
	for _, c := range calls {
		if c.Method == method && (strings.Contains(c.Text, substr) || strings.Contains(c.Raw, substr)) {
			return true
		}
	}
	return false
}

func TestSetupCommandsShowsStatsOnlyToAdmins(t *testing.T) {
	fake := &fakeTelegram{}
	router, _ := newTestRouter(t, fake)
	router.SetupCommands(t.Context())
	calls := fake.take()
	if !hasCall(calls, "setMyCommands", `"reminder"`) || hasCall(calls, "setMyCommands", `"stats"`) || hasCall(calls, "setMyCommands", `"scope"`) {
		t.Fatalf("without admins: %+v", calls)
	}

	router.SetAdmins([]int64{42})
	router.SetupCommands(t.Context())
	var defaults, admin int
	for _, c := range fake.take() {
		if c.Method != "setMyCommands" {
			continue
		}
		switch {
		case !strings.Contains(c.Raw, `"scope"`):
			defaults++
			if strings.Contains(c.Raw, `"stats"`) {
				t.Fatalf("default list shows /stats: %s", c.Raw)
			}
		case strings.Contains(c.Raw, `"scope":{"type":"chat","chat_id":42}`):
			admin++
			if !strings.Contains(c.Raw, `"stats"`) || !strings.Contains(c.Raw, `"reminder"`) {
				t.Fatalf("admin list lacks commands: %s", c.Raw)
			}
		default:
			t.Fatalf("unexpected scope: %s", c.Raw)
		}
	}
	if defaults != 1 || admin != 1 {
		t.Fatalf("setMyCommands calls: default=%d admin=%d", defaults, admin)
	}
}
