package alert

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type sent struct {
	chat int64
	text string
}

type fakeSender struct {
	mu   sync.Mutex
	sent []sent
	err  error
}

func (f *fakeSender) send(_ context.Context, chat int64, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sent{chat, text})
	return f.err
}

func (f *fakeSender) all() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent(nil), f.sent...)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T, chats ...int64) (*slog.Logger, *Notifier, *fakeSender, *bytes.Buffer, *clock) {
	t.Helper()
	var buf bytes.Buffer
	base := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	fs := &fakeSender{}
	n := NewNotifier(chats, fs.send, base, time.FixedZone("UZT", 5*3600), "473cd838c417f022a295931d9da8abece4ae82c1")
	c := &clock{t: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	n.now = c.now
	t.Cleanup(func() { n.Close(time.Second) })
	return slog.New(NewHandler(base, n)), n, fs, &buf, c
}

func TestErrorRecordsReachEveryAdmin(t *testing.T) {
	logger, n, fs, buf, _ := setup(t, 111, 222)
	logger.Info("all good")
	logger.Warn("slow request")
	logger.Error("database backup failed", "err", errors.New("disk <full> & broken"), "file", "db.sqlite")
	n.Close(time.Second)

	got := fs.all()
	if len(got) != 2 || got[0].chat != 111 || got[1].chat != 222 || got[0].text != got[1].text {
		t.Fatalf("sent: %+v", got)
	}
	text := got[0].text
	for _, want := range []string{
		"🚨 <b>Botda xato</b>",
		"<code>database backup failed</code>",
		"<b>err</b>: disk &lt;full&gt; &amp; broken",
		"<b>file</b>: db.sqlite",
		"(Toshkent) · versiya 473cd83",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("alert lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "takrorlandi") {
		t.Fatalf("first alert must not report repeats:\n%s", text)
	}
	logs := buf.String()
	for _, want := range []string{"all good", "slow request", "database backup failed"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("log lacks %q:\n%s", want, logs)
		}
	}
}

func TestRepeatsAreSentOncePerWindow(t *testing.T) {
	logger, n, fs, _, c := setup(t, 111)
	for range 5 {
		logger.Error("api request failed", "route", "GET /api/v1/me")
	}
	c.add(repeatQuiet - time.Minute)
	logger.Error("api request failed")
	c.add(2 * time.Minute) // now past the window
	logger.Error("api request failed")
	logger.Error("another failure")
	n.Close(time.Second)

	got := fs.all()
	if len(got) != 3 {
		t.Fatalf("want 3 alerts, got %d: %+v", len(got), got)
	}
	if strings.Contains(got[0].text, "takrorlandi") || !strings.Contains(got[1].text, "yana 5 marta takrorlandi") ||
		!strings.Contains(got[2].text, "another failure") {
		t.Fatalf("alerts: %+v", got)
	}
}

func TestHourlyCap(t *testing.T) {
	logger, n, fs, _, c := setup(t, 111)
	for i := range maxPerHour + 5 {
		logger.Error(fmt.Sprintf("failure %d", i))
	}
	c.add(time.Hour)
	logger.Error("failure after an hour")
	n.Close(time.Second)

	got := fs.all()
	if len(got) != maxPerHour+1 || !strings.Contains(got[len(got)-1].text, "failure after an hour") {
		t.Fatalf("want %d alerts ending with the late one, got %d", maxPerHour+1, len(got))
	}
}

func TestCanceledWorkIsNotAlerted(t *testing.T) {
	logger, n, fs, buf, _ := setup(t, 111)
	logger.Error("upsert user failed", "err", fmt.Errorf("query: %w", context.Canceled))
	n.Close(time.Second)
	if got := fs.all(); len(got) != 0 {
		t.Fatalf("canceled work alerted: %+v", got)
	}
	if !strings.Contains(buf.String(), "upsert user failed") {
		t.Fatalf("canceled work must still be logged: %s", buf.String())
	}
}

func TestAttrsAndGroupsAreKept(t *testing.T) {
	logger, n, fs, _, _ := setup(t, 111)
	logger.With("component", "offsite").WithGroup("s3").Error("upload failed", "status", 403, slog.Group("req", "id", "r1"))
	n.Close(time.Second)
	got := fs.all()
	if len(got) != 1 {
		t.Fatalf("sent: %+v", got)
	}
	for _, want := range []string{"<b>component</b>: offsite", "<b>s3.status</b>: 403", "<b>s3.req.id</b>: r1"} {
		if !strings.Contains(got[0].text, want) {
			t.Fatalf("alert lacks %q:\n%s", want, got[0].text)
		}
	}
}

func TestLongAlertsStayUnderTelegramLimit(t *testing.T) {
	logger, n, fs, _, _ := setup(t, 111)
	long := strings.Repeat("ж", 5000)
	logger.Error("panic in http handler", "recover", long, "stack", long, "more", long, "tail", long)
	n.Close(time.Second)
	got := fs.all()
	if len(got) != 1 {
		t.Fatalf("sent: %+v", got)
	}
	text := got[0].text
	if utf8.RuneCountInString(text) > maxTextRune+50 || !strings.Contains(text, "qolgani logda") {
		t.Fatalf("alert is %d runes, ends %q", utf8.RuneCountInString(text), text[len(text)-60:])
	}
	if strings.Count(text, "<code>") != strings.Count(text, "</code>") || strings.Count(text, "<b>") != strings.Count(text, "</b>") {
		t.Fatalf("truncation broke HTML tags")
	}
}

func TestDeliveryFailureIsLoggedNotRealerted(t *testing.T) {
	logger, n, fs, buf, _ := setup(t, 111)
	fs.err = errors.New("telegram sendMessage error 400: chat not found")
	logger.Error("database backup failed")
	n.Close(time.Second)
	if got := fs.all(); len(got) != 1 {
		t.Fatalf("want exactly one attempt, got %+v", got)
	}
	if !strings.Contains(buf.String(), "error alert not delivered") {
		t.Fatalf("delivery failure not logged: %s", buf.String())
	}
}

func TestNothingIsSentAfterClose(t *testing.T) {
	logger, n, fs, _, _ := setup(t, 111)
	n.Close(time.Second)
	logger.Error("late failure")
	n.Close(time.Second) // second Close is a no-op
	if got := fs.all(); len(got) != 0 {
		t.Fatalf("sent after close: %+v", got)
	}
}
