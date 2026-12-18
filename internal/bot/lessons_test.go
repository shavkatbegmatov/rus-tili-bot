package bot

import (
	"strings"
	"testing"
	"unicode/utf8"

	"rus_tili_bot/internal/db"
)

// A lesson is shown as one Telegram message. The client cuts anything over 4000 characters,
// which would drop the end of the dialogue and could break the HTML, so every lesson must fit.
func TestEveryLessonFitsInOneMessage(t *testing.T) {
	fake := &fakeTelegram{}
	router, _ := newTestRouter(t, fake)
	user := db.User{TelegramID: 1, Level: "A1"}
	for _, l := range router.catalog.AllLessons {
		router.renderLesson(t.Context(), 1, 0, user, l)
		calls := fake.take()
		if len(calls) != 1 || calls[0].Method != "sendMessage" {
			t.Fatalf("%s: calls %+v", l.ID, calls)
		}
		text := calls[0].Text
		last := l.Dialogue[len(l.Dialogue)-1]
		if n := utf8.RuneCountInString(text); n > 3800 || !strings.Contains(text, last.Ru) {
			t.Errorf("%s: %d characters, the limit is 4000 (keep a margin of 200)", l.ID, n)
		}
	}
}
