// Package alert sends serious errors from the logs to the bot's admins in Telegram.
//
// Handler wraps the normal slog handler: every record is still written to the log, and records
// at Error level are also handed to a Notifier, which sends them in the background. The same
// message is sent at most once per quiet window, and there is an hourly cap, so a failure that
// repeats on every request does not flood the admin chat.
package alert

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	queueSize    = 32
	repeatQuiet  = 30 * time.Minute // the same log message is sent at most once per this window
	maxPerHour   = 20
	maxKeys      = 256
	sendTimeout  = 10 * time.Second
	maxValueRune = 1000 // per attribute value
	maxTextRune  = 3500 // Telegram allows 4096
)

// SendFunc delivers one HTML message to one chat.
type SendFunc func(ctx context.Context, chatID int64, text string) error

// Notifier queues alerts and sends them to every admin chat from one background goroutine.
type Notifier struct {
	chats   []int64
	send    SendFunc
	loc     *time.Location
	version string
	log     *slog.Logger // writes without alerts, for the notifier's own problems
	now     func() time.Time

	mu       sync.Mutex
	seen     map[string]*seenState
	sentHour []time.Time
	closed   bool

	queue chan string
	done  chan struct{}
}

type seenState struct {
	last       time.Time
	suppressed int // repeats not sent since last
}

// NewNotifier starts the sender. base is the plain log handler: the notifier logs its own
// delivery failures there as warnings, so they never turn into alerts. Call Close on shutdown.
func NewNotifier(chats []int64, send SendFunc, base slog.Handler, loc *time.Location, version string) *Notifier {
	n := &Notifier{
		chats:   slices.Clone(chats),
		send:    send,
		loc:     loc,
		version: version,
		log:     slog.New(base),
		now:     time.Now,
		seen:    make(map[string]*seenState),
		queue:   make(chan string, queueSize),
		done:    make(chan struct{}),
	}
	go n.run()
	return n
}

func (n *Notifier) run() {
	defer close(n.done)
	for text := range n.queue {
		for _, chat := range n.chats {
			ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
			err := n.send(ctx, chat, text)
			cancel()
			if err != nil {
				n.log.Warn("error alert not delivered", "err", err)
			}
		}
	}
}

// Close stops taking new alerts and waits up to timeout for the queued ones to be sent.
func (n *Notifier) Close(timeout time.Duration) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	n.closed = true
	close(n.queue)
	n.mu.Unlock()
	select {
	case <-n.done:
	case <-time.After(timeout):
	}
}

func (n *Notifier) notify(rec slog.Record, fields []field) {
	now := n.now()
	key := rec.Message

	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	st := n.seen[key]
	if st == nil {
		if len(n.seen) >= maxKeys {
			n.prune(now)
		}
		st = &seenState{}
		n.seen[key] = st
	}
	if !st.last.IsZero() && now.Sub(st.last) < repeatQuiet {
		st.suppressed++
		return
	}
	n.sentHour = slices.DeleteFunc(n.sentHour, func(t time.Time) bool { return now.Sub(t) >= time.Hour })
	if len(n.sentHour) >= maxPerHour {
		st.suppressed++
		return
	}
	select {
	case n.queue <- n.format(rec, fields, st.suppressed, now):
		st.last = now
		st.suppressed = 0
		n.sentHour = append(n.sentHour, now)
	default:
		st.suppressed++ // queue full: the line is still in the log
	}
}

// prune forgets messages that are outside the quiet window; if that is not enough, it forgets all.
func (n *Notifier) prune(now time.Time) {
	for k, st := range n.seen {
		if now.Sub(st.last) >= repeatQuiet && st.suppressed == 0 {
			delete(n.seen, k)
		}
	}
	if len(n.seen) >= maxKeys {
		clear(n.seen)
	}
}

func (n *Notifier) format(rec slog.Record, fields []field, repeats int, now time.Time) string {
	var b strings.Builder
	b.WriteString("🚨 <b>Botda xato</b>\n<code>")
	b.WriteString(html.EscapeString(truncate(rec.Message, maxValueRune)))
	b.WriteString("</code>\n")
	if len(fields) > 0 {
		b.WriteString("\n")
		for _, f := range fields {
			fmt.Fprintf(&b, "<b>%s</b>: %s\n", html.EscapeString(f.key), html.EscapeString(truncate(f.value, maxValueRune)))
		}
	}
	if repeats > 0 {
		fmt.Fprintf(&b, "\n🔁 Oldingi xabardan beri yana %d marta takrorlandi.\n", repeats)
	}
	at := rec.Time
	if at.IsZero() {
		at = now
	}
	version := n.version
	if len(version) > 7 {
		version = version[:7]
	}
	fmt.Fprintf(&b, "\n🕒 %s (Toshkent) · versiya %s", at.In(n.loc).Format("02.01.2006 15:04:05"), html.EscapeString(version))
	return closeTruncated(b.String())
}

// closeTruncated keeps the message under Telegram's limit without cutting an HTML tag or entity:
// the tail is dropped at a line break and the text is closed with a note.
func closeTruncated(s string) string {
	if utf8.RuneCountInString(s) <= maxTextRune {
		return s
	}
	cut := string([]rune(s)[:maxTextRune])
	if i := strings.LastIndex(cut, "\n"); i > 0 {
		cut = cut[:i]
	}
	if strings.Count(cut, "<code>") > strings.Count(cut, "</code>") {
		cut += "</code>"
	}
	return cut + "\n… (qolgani logda)"
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

// field is one flattened log attribute; key carries its group path ("group.key").
type field struct {
	key, value string
}

func appendFields(dst []field, groups []string, a slog.Attr) []field {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return dst
	}
	if a.Value.Kind() == slog.KindGroup {
		sub := groups
		if a.Key != "" {
			sub = append(slices.Clip(groups), a.Key)
		}
		for _, g := range a.Value.Group() {
			dst = appendFields(dst, sub, g)
		}
		return dst
	}
	key := a.Key
	if len(groups) > 0 {
		key = strings.Join(groups, ".") + "." + key
	}
	return append(dst, field{key: key, value: a.Value.String()})
}

// Handler writes every record to next and also passes Error records to the Notifier.
type Handler struct {
	next   slog.Handler
	n      *Notifier
	fields []field // from WithAttrs
	groups []string
}

// NewHandler wraps next so that Error records also reach n.
func NewHandler(next slog.Handler, n *Notifier) *Handler {
	return &Handler{next: next, n: n}
}

// Enabled reports whether next writes the level; Error records are always taken for alerts.
func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelError || h.next.Enabled(ctx, level)
}

// Handle queues an alert for Error records and writes the record to next.
func (h *Handler) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Level >= slog.LevelError {
		fields := slices.Clone(h.fields)
		canceled := false
		rec.Attrs(func(a slog.Attr) bool {
			if err, ok := a.Value.Any().(error); ok && errors.Is(err, context.Canceled) {
				canceled = true
			}
			fields = appendFields(fields, h.groups, a)
			return true
		})
		// Work cut short by a shutdown or a client that left is not worth waking anyone up.
		if !canceled {
			h.n.notify(rec, fields)
		}
	}
	if !h.next.Enabled(ctx, rec.Level) {
		return nil
	}
	return h.next.Handle(ctx, rec)
}

// WithAttrs returns a handler whose records, and alerts, carry attrs.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h2 := *h
	h2.next = h.next.WithAttrs(attrs)
	h2.fields = slices.Clip(h.fields)
	for _, a := range attrs {
		h2.fields = appendFields(h2.fields, h.groups, a)
	}
	return &h2
}

// WithGroup returns a handler that puts later attributes under name.
func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	h2 := *h
	h2.next = h.next.WithGroup(name)
	h2.groups = append(slices.Clip(h.groups), name)
	return &h2
}
