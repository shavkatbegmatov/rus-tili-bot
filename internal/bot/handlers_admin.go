package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
	"rus_tili_bot/internal/version"
)

// sendStats shows bot-wide aggregate statistics to an admin. Only counts are shown, never
// anything that identifies a user.
func (r *Router) sendStats(ctx context.Context, chatID, messageID int64) {
	now := time.Now()
	st, err := r.store.GetBotStats(ctx, now, r.aiLimit)
	if err != nil {
		r.logger.Error("bot stats failed", "err", err)
		r.editOrSend(ctx, chatID, messageID, "Statistikani hisoblashda xatolik yuz berdi.", nil)
		return
	}
	markup := &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: "🔄 Yangilash", CallbackData: "admin:stats"}}},
	}
	r.editOrSend(ctx, chatID, messageID, formatStats(st, now), markup)
}

func (r *Router) handleAdminCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if !r.isAdmin(user.TelegramID) || len(parts) < 2 || parts[1] != "stats" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Yangilandi")
	r.sendStats(ctx, chatID, messageID)
}

func formatStats(st db.BotStats, now time.Time) string {
	commit := version.Commit
	if len(commit) > 7 {
		commit = commit[:7]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "📈 <b>Bot statistikasi</b>\n%s (Toshkent) · versiya <code>%s</code>\n\n",
		now.In(db.TashkentTZ).Format("02.01.2006 15:04"), telegram.EscapeHTML(commit))

	fmt.Fprintf(&sb, "👥 <b>O‘quvchilar: %d</b>\n", st.Users)
	fmt.Fprintf(&sb, "➕ Yangi: bugun %d · 7 kunda %d\n", st.NewToday, st.NewWeek)
	fmt.Fprintf(&sb, "👀 Bugun botni yoki ilovani ochgan: %d\n\n", st.SeenToday)

	sb.WriteString("🔥 <b>Faol o‘quvchilar</b> (kamida bitta mashq yoki AI so‘rov)\n")
	fmt.Fprintf(&sb, "Bugun %d · 7 kunda %d · 30 kunda %d\n", st.ActiveToday, st.ActiveWeek, st.ActiveMonth)
	fmt.Fprintf(&sb, "Streak ≥3 kun: %d · ≥7 kun: %d\n\n", st.Streak3, st.Streak7)

	sb.WriteString("🔁 <b>Qaytganlar</b> (oxirgi 30 kunda qo‘shilganlar)\n")
	fmt.Fprintf(&sb, "Ertasi kuni: %s\n", percent(st.NextDayBack, st.NextDayCohort))
	fmt.Fprintf(&sb, "Birinchi hafta ichida: %s\n\n", percent(st.FirstWeekBack, st.FirstWeekCohort))

	sb.WriteString("📚 <b>Bugun / 7 kunda</b>\n")
	fmt.Fprintf(&sb, "⭐ XP: %d / %d\n", st.XPToday, st.XPWeek)
	fmt.Fprintf(&sb, "📖 Tugatilgan darslar: %d / %d\n", st.LessonsToday, st.LessonsWeek)
	fmt.Fprintf(&sb, "🃏 Takrorlangan so‘zlar: %d / %d\n", st.WordsToday, st.WordsWeek)
	fmt.Fprintf(&sb, "🎯 Testlar: %d / %d\n", st.QuizzesToday, st.QuizzesWeek)
	fmt.Fprintf(&sb, "🤖 AI so‘rovlar: %d / %d (bugun limitga yetgan: %d)\n\n", st.AIToday, st.AIWeek, st.AILimitHitToday)

	fmt.Fprintf(&sb, "🎓 Daraja: A1 %d · A2 %d · B1 %d (daraja testini topshirgan: %d)\n",
		st.LevelA1, st.LevelA2, st.LevelB1, st.PlacementDone)
	fmt.Fprintf(&sb, "⏰ Eslatma: yoqilgan %d · o‘chirgan %d · botni bloklagan %d · bugun yuborilgan %d",
		st.RemindersOn, st.RemindersOff, st.BotBlocked, st.RemindedToday)
	return sb.String()
}

// percent formats part of total as "42% (21 / 50)", or a dash when there is nothing to count yet.
func percent(part, total int) string {
	if total <= 0 {
		return "— (hali ma'lumot yo‘q)"
	}
	return fmt.Sprintf("%d%% (%d / %d)", (part*100+total/2)/total, part, total)
}
