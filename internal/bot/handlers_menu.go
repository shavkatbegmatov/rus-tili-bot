package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

func (r *Router) sendMainMenu(ctx context.Context, chatID int64, user db.User) {
	_, _ = r.tg.SendMessage(ctx, chatID, r.welcomeText(user), r.mainMenuMarkup())
}

func (r *Router) welcomeText(user db.User) string {
	return fmt.Sprintf(
		"🇷🇺 <b>Rus Tili Akademiyasi</b>ga xush kelibsiz, <b>%s</b>!\n\n"+
			"📊 Daraja: <b>%s</b>  |  ⭐ XP: <b>%d</b>  |  🔥 Streak: <b>%d kun</b>\n\n"+
			"Nimadan boshlaymiz? Quyidagi bo‘limlardan birini tanlang:",
		telegram.EscapeHTML(user.FirstName),
		telegram.EscapeHTML(user.Level),
		user.XP,
		user.StreakDays,
	)
}

func (r *Router) mainMenuMarkup() *telegram.InlineKeyboardMarkup {
	var rows [][]telegram.InlineKeyboardButton
	if r.webAppURL != "" {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: "🚀 Mini Ilovani ochish (Interaktiv)", WebApp: &telegram.WebAppInfo{URL: r.webAppURL}},
		})
	}
	rows = append(rows,
		[]telegram.InlineKeyboardButton{
			{Text: "📚 Darslar (A1–B1)", CallbackData: "menu:lessons"},
			{Text: "🃏 So‘z yodlash (SRS)", CallbackData: "menu:words"},
		},
		[]telegram.InlineKeyboardButton{
			{Text: "🎯 Kunlik test", CallbackData: "menu:quiz"},
			{Text: "🧭 Darajani aniqlash", CallbackData: "menu:placement"},
		},
		[]telegram.InlineKeyboardButton{
			{Text: "🤖 AI Repetitor", CallbackData: "menu:tutor"},
			{Text: "🎙 Talaffuz mashqi", CallbackData: "menu:pronounce"},
		},
		[]telegram.InlineKeyboardButton{
			{Text: "🧩 Kelishiklar", CallbackData: "menu:cases"},
			{Text: "🎭 Rol o‘yinlari", CallbackData: "menu:roleplay"},
		},
		[]telegram.InlineKeyboardButton{
			{Text: "📊 Profil", CallbackData: "menu:profile"},
			{Text: "🏆 Reyting", CallbackData: "menu:leaderboard"},
		},
	)
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (r *Router) sendProfile(ctx context.Context, chatID, messageID int64, user db.User) {
	now := time.Now()
	act, _ := r.store.GetTodayActivity(ctx, user.TelegramID, now)
	completed, _ := r.store.ListCompletedLessons(ctx, user.TelegramID)
	srsStats, _ := r.store.GetSRSStats(ctx, user.TelegramID, now)
	rank, _ := r.store.GetUserRank(ctx, user.TelegramID)

	goal := user.DailyGoalXP
	if goal <= 0 {
		goal = 50
	}
	bar := progressBar(act.XPEarned, goal, 10)
	aiRemaining := r.aiLimit - act.AIRequests
	if aiRemaining < 0 {
		aiRemaining = 0
	}
	aiStatus := fmt.Sprintf("%d / %d qoldi", aiRemaining, r.aiLimit)
	if !r.gemini.IsEnabled() {
		aiStatus = "o‘chiq (GEMINI_API_KEY kiritilmagan)"
	}

	text := fmt.Sprintf(
		"📊 <b>Sizning profilingiz</b>\n\n"+
			"👤 Ism: <b>%s</b>\n"+
			"🎓 Daraja: <b>%s</b>  |  🏆 O‘rin: <b>#%d</b>\n"+
			"⭐ Jami XP: <b>%d</b>\n"+
			"🔥 Streak: <b>%d kun</b> (rekord: %d kun)\n\n"+
			"📅 <b>Bugungi maqsad (%d XP):</b>\n"+
			"%s <b>%d / %d XP</b>\n\n"+
			"📚 Tugatilgan darslar: <b>%d / %d</b>\n"+
			"🃏 SRS lug‘at: <b>%d</b> ta so‘z (navbatda: %d, yodlangan: %d)\n"+
			"🤖 Bugungi AI limiti: <b>%s</b>\n"+
			"⏰ Kunlik eslatma: <b>%s</b>",
		telegram.EscapeHTML(user.FirstName),
		telegram.EscapeHTML(user.Level),
		rank,
		user.XP,
		user.StreakDays,
		user.LongestStreak,
		goal,
		bar,
		act.XPEarned,
		goal,
		len(completed),
		len(r.catalog.AllLessons),
		srsStats.TotalEnrolled,
		srsStats.DueNow,
		srsStats.Mastered,
		aiStatus,
		formatReminderHour(user.ReminderHour),
	)

	markup := &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{
				{Text: "🧭 Daraja testi", CallbackData: "menu:placement"},
				{Text: "⏰ Eslatma", CallbackData: "rem:menu"},
			},
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	}
	r.editOrSend(ctx, chatID, messageID, text, markup)
}

func (r *Router) sendLeaderboard(ctx context.Context, chatID, messageID int64, user db.User) {
	entries, err := r.store.GetLeaderboard(ctx, 10)
	if err != nil {
		r.editOrSend(ctx, chatID, messageID, "Reytingni yuklashda xatolik yuz berdi.", r.backHomeMarkup())
		return
	}
	rank, _ := r.store.GetUserRank(ctx, user.TelegramID)

	var sb strings.Builder
	sb.WriteString("🏆 <b>Eng faol o‘quvchilar (Top 10)</b>\n\n")
	if len(entries) == 0 {
		sb.WriteString("Hozircha ishtirokchilar yo‘q.")
	} else {
		for _, e := range entries {
			medal := fmt.Sprintf("%d.", e.Rank)
			switch e.Rank {
			case 1:
				medal = "🥇"
			case 2:
				medal = "🥈"
			case 3:
				medal = "🥉"
			}
			you := ""
			if e.TelegramID == user.TelegramID {
				you = " (Siz)"
			}
			sb.WriteString(fmt.Sprintf("%s <b>%s</b>%s — %d XP · %s · 🔥%d\n",
				medal, telegram.EscapeHTML(e.FirstName), you, e.XP, telegram.EscapeHTML(e.Level), e.StreakDays))
		}
	}
	sb.WriteString(fmt.Sprintf("\n📍 Sizning o‘rningiz: <b>#%d</b> (%d XP)", rank, user.XP))

	r.editOrSend(ctx, chatID, messageID, sb.String(), r.backHomeMarkup())
}

func (r *Router) sendHelp(ctx context.Context, chatID, messageID int64) {
	text := "ℹ️ <b>Rus Tili Bot — Qo‘llanma</b>\n\n" +
		"📚 <b>/lessons</b> — A1, A2, B1 darajadagi darslar (o‘zbekcha qoidalar, urg‘ular, dialog va audio).\n" +
		"🃏 <b>/words</b> — SM-2 aqlli takrorlash (kartochkalar qiyin so‘zlarni ko‘proq, osonlarini kamroq ko‘rsatadi).\n" +
		"🎯 <b>/quiz</b> — Darajangizga mos 5 savolli kunlik test.\n" +
		"🧭 <b>/placement</b> — 12 savolli daraja aniqlash testi (A1 / A2 / B1).\n" +
		"🧩 <b>/cases</b> — Kelishik trenajyori: 6 kelishik qoidasi va mashqlari, xato qilingan gaplar keyinroq yana so‘raladi.\n" +
		"🤖 <b>/tutor</b> — Gemini AI repetitor: ruscha suhbat, xato tuzatish va tarjima.\n" +
		"🎭 <b>/roleplay</b> — Rol o‘yinlari: kafe, shifokor, ish suhbati, bank kabi vaziyatlarda AI bilan suhbat, oxirida baho va xatolar tahlili.\n" +
		"🎙 <b>/pronounce</b> — Ruscha gaplarni ovozli xabar qilib yuboring — AI talaffuzingizni baholab beradi!\n" +
		"📊 <b>/profile</b> — XP, streak va kunlik maqsad statistikasi.\n" +
		"⏰ <b>/reminder</b> — Kunlik eslatma vaqtini tanlash yoki o‘chirish."

	r.editOrSend(ctx, chatID, messageID, text, r.backHomeMarkup())
}

func (r *Router) backHomeMarkup() *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	}
}

func progressBar(current, target, width int) string {
	if target <= 0 {
		target = 50
	}
	filled := (current * width) / target
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("▓", filled) + strings.Repeat("░", width-filled)
}
