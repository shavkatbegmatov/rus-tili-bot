package bot

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const (
	RolePlayMaxTurns      = 8   // learner answers per role-play; keeps the stored history and the AI cost bounded
	RolePlayMaxInputRunes = 600 // one answer; longer texts are not dialogue lines
	RolePlayTurnXP        = 5
	RolePlayFinishXP      = 20
	RolePlayMinTurnsForXP = 3 // the finish bonus needs a real conversation
)

// isRolePlayMode reports whether an AI mode is a role-play; the mode is the scenario ID (e.g. "rp_cafe").
func isRolePlayMode(mode string) bool {
	return strings.HasPrefix(mode, "rp_")
}

// RolePlaySetup builds the AI character setup from a curriculum role-play scenario.
func RolePlaySetup(sc curriculum.RolePlay) ai.RolePlaySetup {
	return ai.RolePlaySetup{
		TitleUz:   sc.TitleUz,
		RoleRu:    sc.RoleRu,
		PersonaRu: sc.PersonaRu,
		SettingUz: sc.SettingUz,
		GoalsUz:   sc.GoalsUz,
	}
}

func (r *Router) sendRolePlayMenu(ctx context.Context, chatID, messageID int64, user db.User) {
	_ = r.store.SetAIMode(ctx, user.TelegramID, "")
	if !r.gemini.IsEnabled() {
		r.editOrSend(ctx, chatID, messageID,
			"🎭 <b>Rol o‘yinlari hozircha o‘chiq</b>\n\nServerda <code>GEMINI_API_KEY</code> sozlanmagan.",
			r.backHomeMarkup())
		return
	}

	text := fmt.Sprintf("🎭 <b>Rol o‘yinlari</b>\n\n"+
		"Hayotiy vaziyatni tanlang. AI suhbatdosh rolini o‘ynaydi (ofitsiant, shifokor, bank xodimi…), siz ruscha javob yozasiz. "+
		"Xato qilsangiz, u darhol to‘g‘ri variantni ko‘rsatadi, oxirida esa baho va xatolar tahlilini olasiz.\n\n"+
		"Darajangiz: <b>%s</b>. Har bir javob 1 ta AI so‘rovi hisoblanadi.",
		telegram.EscapeHTML(user.Level))

	var rows [][]telegram.InlineKeyboardButton
	for _, sc := range r.catalog.RolePlays {
		rows = append(rows, []telegram.InlineKeyboardButton{{
			Text:         fmt.Sprintf("%s %s · %s", sc.Emoji, sc.TitleUz, sc.Level),
			CallbackData: "rp:start:" + sc.ID,
		}})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func rolePlayCardText(sc curriculum.RolePlay) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "🎭 <b>%s %s</b> (%s)\n<i>Suhbatdoshingiz: %s</i>\n\n",
		sc.Emoji, telegram.EscapeHTML(sc.TitleUz), telegram.EscapeHTML(sc.Level), telegram.EscapeHTML(sc.RoleUz))
	fmt.Fprintf(&sb, "📍 <b>Vaziyat:</b> %s\n\n🎯 <b>Vazifangiz:</b>\n", telegram.EscapeHTML(sc.SettingUz))
	for i, g := range sc.GoalsUz {
		fmt.Fprintf(&sb, "%d. %s\n", i+1, telegram.EscapeHTML(g))
	}
	sb.WriteString("\n🗣 <b>Yordamchi iboralar:</b>\n")
	for _, p := range sc.Phrases {
		fmt.Fprintf(&sb, "• <b>%s</b> — %s\n", telegram.EscapeHTML(p.Stress), telegram.EscapeHTML(p.Uz))
	}
	if sc.NoteUz != "" {
		fmt.Fprintf(&sb, "\n⚠️ <i>%s</i>\n", telegram.EscapeHTML(sc.NoteUz))
	}
	fmt.Fprintf(&sb, "\n✍️ Ruscha javob yozing. %d ta javobdan keyin yoki istalgan payt «🏁 Yakunlash» tugmasi bilan tahlil olasiz.", RolePlayMaxTurns)
	return sb.String()
}

// rolePlayLineHTML shows one line of the AI character: the Russian line, its translation and an optional 💡 correction.
func rolePlayLineHTML(sc curriculum.RolePlay, reply string) string {
	return fmt.Sprintf("%s <b>%s:</b> %s", sc.Emoji, telegram.EscapeHTML(sc.RoleRu), telegram.FormatAITextHTML(reply))
}

func (r *Router) rolePlayMarkup() *telegram.InlineKeyboardMarkup {
	var rows [][]telegram.InlineKeyboardButton
	if r.tts.IsEnabled() {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: "🔊 Tinglash", CallbackData: "ai:speak_last"},
			{Text: "🎧 Avto-ovoz", CallbackData: "ai:toggle_voice"},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{
		{Text: "🏁 Yakunlash va tahlil", CallbackData: "rp:finish"},
		{Text: "🚪 Chiqish", CallbackData: "menu:home"},
	})
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// rolePlayAfterMarkup is attached to the review; its buttons open new messages so the review stays readable.
func rolePlayAfterMarkup(sc curriculum.RolePlay) *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{{
		{Text: "🔁 Qaytadan o‘ynash", CallbackData: "rp:again:" + sc.ID},
		{Text: "🎭 Boshqa vaziyat", CallbackData: "rp:new"},
	}}}
}

func (r *Router) startRolePlay(ctx context.Context, chatID, messageID int64, user db.User, id string) {
	sc, ok := r.catalog.RolePlayByID[id]
	if !ok {
		r.sendRolePlayMenu(ctx, chatID, messageID, user)
		return
	}
	if !r.gemini.IsEnabled() {
		r.sendRolePlayMenu(ctx, chatID, messageID, user) // explains that AI is off
		return
	}

	// A new attempt starts from the character's opening line only.
	opening := sc.OpeningRu + "\n🇺🇿 " + sc.OpeningUz
	if err := r.store.ClearAIMessages(ctx, user.TelegramID, sc.ID); err != nil {
		r.logger.Error("roleplay reset failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi. Birozdan keyin qayta urinib ko‘ring.", nil)
		return
	}
	if err := r.store.AddAIMessage(ctx, user.TelegramID, sc.ID, "model", opening); err != nil {
		r.logger.Error("roleplay start failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi. Birozdan keyin qayta urinib ko‘ring.", nil)
		return
	}
	if err := r.store.SetAIMode(ctx, user.TelegramID, sc.ID); err != nil {
		r.logger.Error("roleplay mode failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi. Birozdan keyin qayta urinib ko‘ring.", nil)
		return
	}

	r.editOrSend(ctx, chatID, messageID, rolePlayCardText(sc), nil)
	_, _ = r.tg.SendMessage(ctx, chatID, rolePlayLineHTML(sc, opening), r.rolePlayMarkup())
}

func (r *Router) handleRolePlayCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "list", "new": // "new" comes from a review and must not overwrite it
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if parts[1] == "new" {
			messageID = 0
		}
		r.sendRolePlayMenu(ctx, chatID, messageID, user)
	case "start", "again":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if parts[1] == "again" {
			messageID = 0
		}
		if len(parts) >= 3 {
			r.startRolePlay(ctx, chatID, messageID, user, parts[2])
		}
	case "finish":
		r.finishRolePlay(ctx, cb, chatID, user)
	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
	}
}

// CountUserTurns returns how many messages in history were sent by the user.
func CountUserTurns(history []db.AIMessage) int {
	n := 0
	for _, m := range history {
		if m.Role == "user" {
			n++
		}
	}
	return n
}

func (r *Router) handleRolePlayText(ctx context.Context, user db.User, chatID int64, sc curriculum.RolePlay, text string) {
	if utf8.RuneCountInString(text) > RolePlayMaxInputRunes {
		_, _ = r.tg.SendMessage(ctx, chatID,
			fmt.Sprintf("Javob juda uzun. Suhbatdagidek qisqa yozing (%d belgigacha).", RolePlayMaxInputRunes), nil)
		return
	}
	history, err := r.store.ListAIMessages(ctx, user.TelegramID, sc.ID, RolePlayMaxTurns*2+1)
	if err != nil {
		r.logger.Error("roleplay history failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi.", nil)
		return
	}
	if len(history) == 0 {
		_, _ = r.tg.SendMessage(ctx, chatID, "Bu suhbat topilmadi. Vaziyatni qaytadan boshlang.", rolePlayAfterMarkup(sc))
		return
	}
	turns := CountUserTurns(history)
	if turns >= RolePlayMaxTurns {
		_, _ = r.tg.SendMessage(ctx, chatID,
			"Bu suhbat yakuniga yetdi. Baho va xatolar tahlilini olish uchun «🏁 Yakunlash» tugmasini bosing.", r.rolePlayMarkup())
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := r.store.CheckAndIncrementAIRateLimit(ctx, user.TelegramID, r.aiLimit, chargedAt)
	if err != nil {
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi.", nil)
		return
	}
	if !allowed {
		_, _ = r.tg.SendMessage(ctx, chatID, fmt.Sprintf("Bugungi AI so‘rovlar limitingiz (%d ta) tugadi. Ertaga davom ettiring!", r.aiLimit), nil)
		return
	}

	stopTyping := r.startTypingLoop(ctx, chatID)
	defer stopTyping()

	chat := make([]ai.ChatMessage, 0, len(history))
	for _, h := range history {
		chat = append(chat, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}
	reply, err := r.gemini.RolePlayReply(ctx, RolePlaySetup(sc), user.Level, chat, text)
	if err != nil {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		r.logger.Warn("gemini roleplay failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
		return
	}

	_ = r.store.AddAIMessage(ctx, user.TelegramID, sc.ID, "user", text)
	_ = r.store.AddAIMessage(ctx, user.TelegramID, sc.ID, "model", reply)
	_, _ = r.store.AddXPAndUpdateStreak(ctx, user.TelegramID, RolePlayTurnXP, 0, 0, time.Now())

	left := RolePlayMaxTurns - (turns + 1)
	footer := fmt.Sprintf("\n\n<i>+%d XP · yana %d ta javob · AI limit: %d qoldi</i>", RolePlayTurnXP, left, remaining)
	if left <= 0 {
		footer = fmt.Sprintf("\n\n<i>+%d XP · Suhbat yakuniga yetdi — tahlil uchun «🏁 Yakunlash» ni bosing.</i>", RolePlayTurnXP)
	}
	_, _ = r.tg.SendMessage(ctx, chatID, rolePlayLineHTML(sc, reply)+footer, r.rolePlayMarkup())
}

// RolePlayTranscript turns the stored history into plain dialogue for grading:
// the character's translations and corrections are left out, only what was said remains.
func RolePlayTranscript(sc curriculum.RolePlay, history []db.AIMessage) string {
	var sb strings.Builder
	for _, m := range history {
		if m.Role == "user" {
			fmt.Fprintf(&sb, "O‘quvchi: %s\n", strings.TrimSpace(m.Content))
			continue
		}
		var said []string
		for _, line := range strings.Split(m.Content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "🇺🇿") || strings.HasPrefix(line, "💡") {
				continue
			}
			said = append(said, line)
		}
		fmt.Fprintf(&sb, "%s: %s\n", sc.RoleRu, strings.Join(said, " "))
	}
	return sb.String()
}

func (r *Router) finishRolePlay(ctx context.Context, cb *telegram.CallbackQuery, chatID int64, user db.User) {
	sc, ok := r.catalog.RolePlayByID[user.AIMode]
	if !ok {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Faol rol o‘yini yo‘q")
		return
	}
	history, err := r.store.ListAIMessages(ctx, user.TelegramID, sc.ID, RolePlayMaxTurns*2+1)
	if err != nil {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
		return
	}
	turns := CountUserTurns(history)
	if turns == 0 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		_, _ = r.store.DeleteAIMessages(ctx, user.TelegramID, sc.ID)
		_ = r.store.SetAIMode(ctx, user.TelegramID, "")
		_, _ = r.tg.SendMessage(ctx, chatID, "Suhbat yakunlandi. Hali birorta javob yozmagan edingiz, shuning uchun tahlil yo‘q.", rolePlayAfterMarkup(sc))
		return
	}

	chargedAt := time.Now()
	allowed, _, err := r.store.CheckAndIncrementAIRateLimit(ctx, user.TelegramID, r.aiLimit, chargedAt)
	if err != nil {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
		return
	}
	if !allowed {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		_, _ = r.tg.SendMessage(ctx, chatID, fmt.Sprintf("Bugungi AI so‘rovlar limitingiz (%d ta) tugadi. Tahlilni ertaga olishingiz mumkin — suhbat saqlanib turadi.", r.aiLimit), nil)
		return
	}
	_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Tahlil tayyorlanmoqda...")
	stopTyping := r.startTypingLoop(ctx, chatID)
	defer stopTyping()

	review, err := r.gemini.RolePlayReview(ctx, RolePlaySetup(sc), user.Level, RolePlayTranscript(sc, history))
	if err != nil {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		r.logger.Warn("gemini roleplay review failed", "scenario", sc.ID, "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, telegram.EscapeHTML(ai.FriendlyErrorUz(err))+"\nSuhbat saqlanib turibdi, «🏁 Yakunlash» ni qayta bosing.", r.rolePlayMarkup())
		return
	}

	// Only the caller that actually removes the history gets the bonus, so a double tap pays once.
	removed, err := r.store.DeleteAIMessages(ctx, user.TelegramID, sc.ID)
	if err != nil {
		r.logger.Error("roleplay cleanup failed", "scenario", sc.ID, "err", err)
	}
	_ = r.store.SetAIMode(ctx, user.TelegramID, "")

	footer := fmt.Sprintf("\n\n<i>Javoblaringiz: %d ta.</i>", turns)
	if removed > 0 && turns >= RolePlayMinTurnsForXP {
		_, _ = r.store.AddXPAndUpdateStreak(ctx, user.TelegramID, RolePlayFinishXP, 0, 0, time.Now())
		footer = fmt.Sprintf("\n\n<i>Javoblaringiz: %d ta · +%d XP</i>", turns, RolePlayFinishXP)
	} else if turns < RolePlayMinTurnsForXP {
		footer = fmt.Sprintf("\n\n<i>Javoblaringiz: %d ta. Yakuniy +%d XP kamida %d ta javobdan keyin beriladi.</i>", turns, RolePlayFinishXP, RolePlayMinTurnsForXP)
	}
	text := fmt.Sprintf("🏁 <b>Tahlil: %s %s</b>\n\n", sc.Emoji, telegram.EscapeHTML(sc.TitleUz)) + telegram.FormatAITextHTML(review) + footer
	_, _ = r.tg.SendMessage(ctx, chatID, text, rolePlayAfterMarkup(sc))
}
