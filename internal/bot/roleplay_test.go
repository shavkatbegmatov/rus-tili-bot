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

// fakeGemini answers generateContent with a fixed text (or an API error) and records request bodies.
type fakeGemini struct {
	mu     sync.Mutex
	bodies []string
	reply  string
	status int // non-zero: answer with this HTTP error
}

func (f *fakeGemini) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(raw))
	reply, status := f.reply, f.status
	f.mu.Unlock()
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":{"code":400,"message":"bad request","status":"INVALID_ARGUMENT"}}`))
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{
		map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": reply}}}},
	}})
}

func (f *fakeGemini) set(reply string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply, f.status = reply, status
}

func (f *fakeGemini) take() []geminiReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]geminiReq, 0, len(f.bodies))
	for _, b := range f.bodies {
		var req geminiReq
		_ = json.Unmarshal([]byte(b), &req)
		out = append(out, req)
	}
	f.bodies = nil
	return out
}

type geminiReq struct {
	SystemInstruction struct {
		Parts []struct{ Text string } `json:"parts"`
	} `json:"systemInstruction"`
	Contents []struct {
		Role  string                  `json:"role"`
		Parts []struct{ Text string } `json:"parts"`
	} `json:"contents"`
}

func (g geminiReq) system() string {
	if len(g.SystemInstruction.Parts) == 0 {
		return ""
	}
	return g.SystemInstruction.Parts[0].Text
}

func newRolePlayRouter(t *testing.T) (*Router, *db.Store, *fakeTelegram, *fakeGemini) {
	t.Helper()
	tgFake := &fakeTelegram{}
	tgSrv := httptest.NewServer(http.HandlerFunc(tgFake.handler))
	t.Cleanup(tgSrv.Close)
	gem := &fakeGemini{reply: "Хорошо.\n🇺🇿 Yaxshi."}
	gemSrv := httptest.NewServer(http.HandlerFunc(gem.handler))
	t.Cleanup(gemSrv.Close)

	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cat, err := curriculum.Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	gemini := ai.NewClient("test-key", "gemini-3.5-flash-lite", "", "")
	gemini.SetBaseURL(gemSrv.URL)
	tts, _ := ai.NewTTSCache(t.TempDir(), gemini)
	tg := telegram.NewClient("test-token")
	tg.SetBaseURL(tgSrv.URL)
	return NewRouter(tg, store, cat, gemini, tts, "", 40, 2, slog.Default()), store, tgFake, gem
}

// sent returns the texts of sendMessage and editMessageText calls, in order.
func sent(calls []tgCall) []string {
	var out []string
	for _, c := range calls {
		if c.Method == "sendMessage" || c.Method == "editMessageText" {
			out = append(out, c.Text)
		}
	}
	return out
}

func lastSent(t *testing.T, calls []tgCall) string {
	t.Helper()
	texts := sent(calls)
	if len(texts) == 0 {
		t.Fatalf("no message sent; calls: %+v", calls)
	}
	return texts[len(texts)-1]
}

func TestRolePlayConversationAndReview(t *testing.T) {
	router, store, tg, gem := newRolePlayRouter(t)
	ctx := t.Context()
	const uid = 501

	router.HandleUpdate(ctx, message(uid, "private", "/roleplay"))
	calls := tg.take()
	if menu := lastSent(t, calls); !strings.Contains(menu, "Rol o‘yinlari") {
		t.Fatalf("menu: %q", menu)
	}
	if raw := calls[len(calls)-1].Raw; !strings.Contains(raw, "rp:start:rp_cafe") || !strings.Contains(raw, "rp:start:rp_bank") {
		t.Fatalf("menu buttons missing: %s", raw)
	}

	router.HandleUpdate(ctx, callback(uid, "rp:start:rp_cafe"))
	texts := sent(tg.take())
	if len(texts) != 2 || !strings.Contains(texts[0], "Vazifangiz") || !strings.Contains(texts[0], "Счёт, пожа́луйста") {
		t.Fatalf("scenario card: %q", texts)
	}
	if !strings.Contains(texts[1], "Что будете заказывать?") {
		t.Fatalf("opening line: %q", texts[1])
	}
	if u, _ := store.GetUser(ctx, uid); u.AIMode != "rp_cafe" {
		t.Fatalf("ai mode %q, want rp_cafe", u.AIMode)
	}

	gem.set("Хорошо, плов и чай.\n🇺🇿 Yaxshi, palov va choy.\n💡 To‘g‘ri: «Я буду плов и чай».", 0)
	router.HandleUpdate(ctx, message(uid, "private", "Я буду плов и чай"))
	reqs := gem.take()
	if len(reqs) != 1 {
		t.Fatalf("want 1 AI call, got %d", len(reqs))
	}
	sys := reqs[0].system()
	for _, want := range []string{"Официант", "борщ — 350", "Hisobni so‘rang"} {
		if !strings.Contains(sys, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	c := reqs[0].Contents
	if len(c) != 3 || c[0].Role != "user" || c[1].Role != "model" || c[2].Role != "user" ||
		!strings.Contains(c[1].Parts[0].Text, "Что будете заказывать?") || c[2].Parts[0].Text != "Я буду плов и чай" {
		t.Fatalf("conversation sent to AI: %+v", c)
	}
	if reply := lastSent(t, tg.take()); !strings.Contains(reply, "Хорошо, плов и чай.") || !strings.Contains(reply, "yana 7 ta javob") {
		t.Fatalf("reply: %q", reply)
	}

	gem.set("Конечно.\n🇺🇿 Albatta.", 0)
	for i := 0; i < RolePlayMaxTurns-1; i++ {
		router.HandleUpdate(ctx, message(uid, "private", fmt.Sprintf("Ответ %d", i)))
	}
	if n := len(gem.take()); n != RolePlayMaxTurns-1 {
		t.Fatalf("want %d AI calls, got %d", RolePlayMaxTurns-1, n)
	}
	if last := lastSent(t, tg.take()); !strings.Contains(last, "Suhbat yakuniga yetdi") {
		t.Fatalf("last turn should say the conversation is over: %q", last)
	}
	router.HandleUpdate(ctx, message(uid, "private", "Ещё один ответ"))
	if n := len(gem.take()); n != 0 {
		t.Fatalf("answer past the limit must not call the AI, got %d calls", n)
	}
	if last := lastSent(t, tg.take()); !strings.Contains(last, "yakuniga yetdi") {
		t.Fatalf("past-limit answer: %q", last)
	}

	before, _ := store.GetUser(ctx, uid)
	if before.XP != RolePlayMaxTurns*RolePlayTurnXP {
		t.Fatalf("XP after %d turns = %d", RolePlayMaxTurns, before.XP)
	}
	gem.set("**Natija:** 8/10 — yaxshi.", 0)
	router.HandleUpdate(ctx, callback(uid, "rp:finish"))
	reqs = gem.take()
	if len(reqs) != 1 || len(reqs[0].Contents) != 1 {
		t.Fatalf("review request: %+v", reqs)
	}
	if !strings.Contains(reqs[0].system(), "Kafeda buyurtma berish") {
		t.Errorf("review prompt lacks the scenario title")
	}
	transcript := reqs[0].Contents[0].Parts[0].Text
	for _, want := range []string{"O‘quvchi: Я буду плов и чай", "Официант: Хорошо, плов и чай.", "Официант: Здравствуйте!"} {
		if !strings.Contains(transcript, want) {
			t.Errorf("transcript lacks %q:\n%s", want, transcript)
		}
	}
	if strings.Contains(transcript, "🇺🇿") || strings.Contains(transcript, "💡") {
		t.Errorf("transcript must hold only what was said:\n%s", transcript)
	}
	if review := lastSent(t, tg.take()); !strings.Contains(review, "<b>Natija:</b> 8/10") || !strings.Contains(review, "+20 XP") {
		t.Fatalf("review message: %q", review)
	}
	after, _ := store.GetUser(ctx, uid)
	if after.XP != before.XP+RolePlayFinishXP || after.AIMode != "" {
		t.Fatalf("after review: XP %d (was %d), mode %q", after.XP, before.XP, after.AIMode)
	}
	if left, _ := store.ListAIMessages(ctx, uid, "rp_cafe", 20); len(left) != 0 {
		t.Fatalf("history kept after review: %d messages", len(left))
	}
	if act, _ := store.GetTodayActivity(ctx, uid, time.Now()); act.AIRequests != RolePlayMaxTurns+1 {
		t.Fatalf("AI requests charged: %d, want %d", act.AIRequests, RolePlayMaxTurns+1)
	}

	// A second tap on the old button neither calls the AI nor pays again.
	router.HandleUpdate(ctx, callback(uid, "rp:finish"))
	if n := len(gem.take()); n != 0 {
		t.Fatalf("second finish called the AI %d times", n)
	}
	calls = tg.take()
	if len(calls) == 0 || !strings.Contains(calls[len(calls)-1].Raw, "Faol rol o") {
		t.Fatalf("second finish answer: %+v", calls)
	}
	if again, _ := store.GetUser(ctx, uid); again.XP != after.XP {
		t.Fatalf("second finish changed XP: %d → %d", after.XP, again.XP)
	}
}

func TestRolePlayGuards(t *testing.T) {
	router, store, tg, gem := newRolePlayRouter(t)
	ctx := t.Context()
	const uid = 502

	router.HandleUpdate(ctx, callback(uid, "rp:start:rp_doctor"))
	tg.take()

	// A voice note inside a role-play is downloaded, transcribed, replied to in character, and saved.
	const voiceUID = 509
	router.HandleUpdate(ctx, callback(voiceUID, "rp:start:rp_doctor"))
	tg.take()
	gem.set("🎤 У меня болит голова.\n\nДавно болит голова?\n🇺🇿 Boshingiz anchadan beri og‘riyaptimi?", 0)
	router.HandleUpdate(ctx, telegram.Update{Message: &telegram.Message{
		MessageID: 2,
		From:      &telegram.User{ID: voiceUID, FirstName: "Sardor"},
		Chat:      telegram.Chat{ID: voiceUID, Type: "private"},
		Voice:     &telegram.Voice{FileID: "voice-1", MimeType: "audio/ogg", FileSize: 10},
	}})
	calls := tg.take()
	gotFile := false
	for _, c := range calls {
		if c.Method == "getFile" {
			gotFile = true
		}
	}
	if !gotFile {
		t.Fatal("expected voice note in role-play to be downloaded via getFile")
	}
	if txt := lastSent(t, calls); !strings.Contains(txt, "У меня болит голова") || !strings.Contains(txt, "Давно болит голова") {
		t.Fatalf("voice role-play reply: %q", txt)
	}
	gem.take()

	// An over-long answer is refused before the quota is charged.
	router.HandleUpdate(ctx, message(uid, "private", strings.Repeat("а", RolePlayMaxInputRunes+1)))
	if txt := lastSent(t, tg.take()); !strings.Contains(txt, "juda uzun") {
		t.Fatalf("long answer: %q", txt)
	}

	// A failed AI call gives the quota back and stores nothing.
	gem.set("", http.StatusBadRequest)
	router.HandleUpdate(ctx, message(uid, "private", "У меня болит голова"))
	if txt := lastSent(t, tg.take()); !strings.Contains(txt, "AI xizmatida vaqtincha uzilish") {
		t.Fatalf("AI error message: %q", txt)
	}
	if act, _ := store.GetTodayActivity(ctx, uid, time.Now()); act.AIRequests != 0 {
		t.Fatalf("quota after failure: %d, want 0", act.AIRequests)
	}
	if hist, _ := store.ListAIMessages(ctx, uid, "rp_doctor", 20); len(hist) != 1 {
		t.Fatalf("history after failure: %d messages, want only the opening", len(hist))
	}
	if n := len(gem.take()); n != 1 {
		t.Fatalf("want 1 AI call (no retry on 400), got %d", n)
	}

	// Finishing without any answer needs no AI call and gives no bonus.
	gem.set("ok", 0)
	router.HandleUpdate(ctx, callback(uid, "rp:finish"))
	if n := len(gem.take()); n != 0 {
		t.Fatalf("empty role-play was sent for review (%d calls)", n)
	}
	if txt := lastSent(t, tg.take()); !strings.Contains(txt, "javob yozmagan") {
		t.Fatalf("empty finish: %q", txt)
	}
	if u, _ := store.GetUser(ctx, uid); u.AIMode != "" || u.XP != 0 {
		t.Fatalf("after empty finish: mode %q, XP %d", u.AIMode, u.XP)
	}

	// A short role-play is reviewed but the finish bonus needs a few answers.
	router.HandleUpdate(ctx, callback(uid, "rp:again:rp_doctor"))
	router.HandleUpdate(ctx, message(uid, "private", "У меня болит горло"))
	router.HandleUpdate(ctx, callback(uid, "rp:finish"))
	if txt := lastSent(t, tg.take()); !strings.Contains(txt, "kamida 3 ta javobdan keyin") {
		t.Fatalf("short review footer: %q", txt)
	}
	if u, _ := store.GetUser(ctx, uid); u.XP != RolePlayTurnXP {
		t.Fatalf("XP after a 1-answer role-play: %d, want %d", u.XP, RolePlayTurnXP)
	}

	// An unknown scenario falls back to the list.
	router.HandleUpdate(ctx, callback(uid, "rp:start:rp_missing"))
	if txt := lastSent(t, tg.take()); !strings.Contains(txt, "Hayotiy vaziyatni tanlang") {
		t.Fatalf("unknown scenario: %q", txt)
	}
}

func TestRolePlayNeedsGemini(t *testing.T) {
	fake := &fakeTelegram{}
	router, _ := newTestRouter(t, fake) // no GEMINI_API_KEY
	router.HandleUpdate(t.Context(), callback(1, "menu:roleplay"))
	if txt := lastSent(t, fake.take()); !strings.Contains(txt, "o‘chiq") {
		t.Fatalf("disabled role-play: %q", txt)
	}
}

func TestExtractRussianForTTSSkipsCorrections(t *testing.T) {
	got := ai.ExtractRussianForTTS("Хорошо, плов и чай.\n🇺🇿 Yaxshi, palov va choy.\n💡 To‘g‘ri: «Я буду плов и чай».")
	if got != "Хорошо, плов и чай." {
		t.Fatalf("got %q", got)
	}
}
