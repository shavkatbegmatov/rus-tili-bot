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
	ttsFiles, ttsBytes := r.tts.Stats()
	r.editOrSend(ctx, chatID, messageID, formatStatsWithCache(st, now, ttsFiles, ttsBytes), markup)
}

func (r *Router) handleAdminCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if !r.isAdmin(user.TelegramID) || len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "stats":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Yangilandi")
		r.sendStats(ctx, chatID, messageID)
	case "bc":
		if len(parts) < 3 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		switch parts[2] {
		case "cancel":
			r.pendingBroadcast.Delete(user.TelegramID)
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bekor qilindi")
			r.editOrSend(ctx, chatID, messageID, "❌ Xabar yuborish bekor qilindi.", nil)
		case "send":
			text, ok := r.pendingBroadcast.Get(user.TelegramID)
			if !ok || strings.TrimSpace(text) == "" {
				_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xabar muddati tugagan")
				r.editOrSend(ctx, chatID, messageID, "Xabar muddati tugagan. /broadcast buyrug‘ini qayta yuboring.", nil)
				return
			}
			r.pendingBroadcast.Delete(user.TelegramID)
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Yuborilmoqda...")
			r.editOrSend(ctx, chatID, messageID, "📤 Xabar yuborish boshlandi...", nil)
			r.wg.Add(1)
			go func() {
				defer r.wg.Done()
				res := r.runBroadcast(context.Background(), text)
				summary := fmt.Sprintf("✅ <b>Broadcast yakunlandi</b>\n\nYuborildi: <b>%d</b>\nBloklagan: <b>%d</b>\nXato: <b>%d</b>",
					res.Sent, res.Blocked, res.Failed)
				_, _ = r.tg.SendMessage(context.Background(), chatID, summary, nil)
			}()
		default:
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		}
	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
	}
}

func (r *Router) handleBroadcastCommand(ctx context.Context, chatID, adminID int64, body string) {
	if strings.TrimSpace(body) == "" {
		_, _ = r.tg.SendMessage(ctx, chatID, "Foydalanish: <code>/broadcast Xabar matni</code>", nil)
		return
	}
	count, err := r.store.CountBroadcastRecipients(ctx)
	if err != nil {
		r.logger.Error("broadcast recipient count failed", "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Qabul qiluvchilar sonini aniqlab bo‘lmadi.", nil)
		return
	}
	r.pendingBroadcast.Set(adminID, body)
	preview := fmt.Sprintf("📣 <b>Xabar ko‘rinishi</b> (qabul qiluvchilar: <b>%d</b>)\n\n%s\n\nYuborishni tasdiqlaysizmi?",
		count, telegram.EscapeHTML(body))
	markup := &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{
				{Text: "✅ Yuborish", CallbackData: "admin:bc:send"},
				{Text: "❌ Bekor qilish", CallbackData: "admin:bc:cancel"},
			},
		},
	}
	_, _ = r.tg.SendMessage(ctx, chatID, preview, markup)
}

const (
	broadcastBatch   = 100
	broadcastSendGap = 50 * time.Millisecond
)

func (r *Router) runBroadcast(ctx context.Context, body string) ReminderRun {
	var run ReminderRun
	escaped := telegram.EscapeHTML(body)
	for offset := 0; ctx.Err() == nil; offset += broadcastBatch {
		ids, err := r.store.ListBroadcastRecipients(ctx, broadcastBatch, offset)
		if err != nil {
			r.logger.Error("list broadcast recipients failed", "err", err)
			break
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			switch err := r.sendReminder(ctx, id, escaped, nil); {
			case err == nil:
				run.Sent++
			case telegram.IsUnreachable(err):
				run.Blocked++
				_ = r.store.SetBotBlocked(ctx, id, true)
			default:
				run.Failed++
			}
			if !sleepCtx(ctx, broadcastSendGap) {
				break
			}
		}
		if len(ids) < broadcastBatch {
			break
		}
	}
	r.logger.Info("broadcast finished", "sent", run.Sent, "blocked", run.Blocked, "failed", run.Failed)
	return run
}

func formatStats(st db.BotStats, now time.Time) string {
	return formatStatsWithCache(st, now, 0, 0)
}

func formatStatsWithCache(st db.BotStats, now time.Time, ttsFiles int, ttsBytes int64) string {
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
	fmt.Fprintf(&sb, "🧩 Kelishik / Fe’l (7 kun): %d / %d\n", st.CasesWeek, st.VerbsWeek)
	fmt.Fprintf(&sb, "📘 Hikoyalar: %d · 📝 Shaxsiy so‘zlar: %d · ⚡ Bellashuvlar: %d\n",
		st.StoriesCompleted, st.CustomWordsTotal, st.DuelsTotal)
	fmt.Fprintf(&sb, "🤖 AI so‘rovlar: %d / %d (bugun limitga yetgan: %d)\n", st.AIToday, st.AIWeek, st.AILimitHitToday)
	fmt.Fprintf(&sb, "🔊 TTS kesh: %d fayl (%.1f MB)\n\n", ttsFiles, float64(ttsBytes)/(1024*1024))

	fmt.Fprintf(&sb, "🎓 Daraja: A1 %d · A2 %d · B1 %d · B2 %d (daraja testini topshirgan: %d)\n",
		st.LevelA1, st.LevelA2, st.LevelB1, st.LevelB2, st.PlacementDone)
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
