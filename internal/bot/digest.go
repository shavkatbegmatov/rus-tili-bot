package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

// SendWeeklyDigests sends the Sunday 19:00 Tashkent weekly summary to active learners once per week.
func (r *Router) SendWeeklyDigests(ctx context.Context, now time.Time) ReminderRun {
	var run ReminderRun
	local := now.In(db.TashkentTZ)
	if local.Weekday() != time.Sunday || local.Hour() < 19 || local.Hour() > 21 {
		return run
	}
	weekKey := db.LocalDateString(db.LocalWeekStart(now))
	candidates, err := r.store.WeeklyDigestCandidates(ctx, weekKey, now, reminderBatch)
	if err != nil {
		if ctx.Err() == nil {
			r.logger.Error("weekly digest candidates failed", "err", err)
		}
		return run
	}
	for _, c := range candidates {
		claimed, err := r.store.ClaimWeeklyDigest(ctx, c.TelegramID, weekKey)
		if err != nil || !claimed {
			continue
		}
		text := formatWeeklyDigest(c)
		markup := &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{
				{{Text: "🧩 Kelishiklar", CallbackData: "menu:cases"}, {Text: "📖 Fe’llar", CallbackData: "menu:verbs"}},
				{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
			},
		}
		switch err := r.sendReminder(ctx, c.TelegramID, text, markup); {
		case err == nil:
			run.Sent++
		case telegram.IsUnreachable(err):
			run.Blocked++
			_ = r.store.SetBotBlocked(ctx, c.TelegramID, true)
		default:
			run.Failed++
			r.logger.Warn("weekly digest send failed", "err", err)
		}
		if !sleepCtx(ctx, reminderSendGap) {
			break
		}
	}
	if run.Sent+run.Blocked+run.Failed > 0 {
		r.logger.Info("weekly digests sent", "week", weekKey, "sent", run.Sent, "blocked", run.Blocked, "failed", run.Failed)
	}
	return run
}

func formatWeeklyDigest(c db.WeeklyDigestCandidate) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "📅 <b>%s, haftalik natijangiz!</b>\n\n", telegram.EscapeHTML(c.FirstName))
	fmt.Fprintf(&sb, "⭐ Bu hafta XP: <b>%d</b>\n", c.XPWeek)
	fmt.Fprintf(&sb, "📚 Tugatilgan darslar: <b>%d</b>\n", c.LessonsWeek)
	fmt.Fprintf(&sb, "🃏 Takrorlangan so‘zlar: <b>%d</b>\n", c.WordsWeek)
	fmt.Fprintf(&sb, "🎯 Bajarilgan mashq/testlar: <b>%d</b>\n", c.QuizzesWeek)
	fmt.Fprintf(&sb, "🔥 Streak: <b>%d kun</b>\n\n", c.StreakDays)
	if c.WeakTopic != "" {
		fmt.Fprintf(&sb, "💡 <b>Keyingi hafta uchun tavsiya:</b> «%s» bo‘yicha 2 daqiqa mashq qilsangiz, xatolar tez tuzaladi!", telegram.EscapeHTML(c.WeakTopic))
	} else {
		sb.WriteString("💡 <b>Keyingi hafta uchun tavsiya:</b> har kuni kamida 10 daqiqa davom etsangiz, natija barqaror o‘sadi!")
	}
	return sb.String()
}
