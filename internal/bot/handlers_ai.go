package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

func (r *Router) enterTutorMode(ctx context.Context, chatID, messageID int64, user db.User, mode string) {
	if mode != "chat" && mode != "fix" && mode != "translate" {
		mode = "chat"
	}
	_ = r.store.SetAIMode(ctx, user.TelegramID, mode)

	if !r.gemini.IsEnabled() {
		text := "🤖 <b>AI Repetitor hozircha o‘chiq</b>\n\n" +
			"Serverda <code>GEMINI_API_KEY</code> sozlanmagan. Kalit qo‘shilgach, bu bo‘limda:\n" +
			"• Ruscha jonli suhbat\n• Gaplarni grammatik tekshirish\n• O‘zbekcha ↔ Ruscha aqlli tarjima ishlaydi."
		r.editOrSend(ctx, chatID, messageID, text, r.backHomeMarkup())
		return
	}

	modeDesc := map[string]string{
		"chat":      "💬 <b>Erkin ruscha suhbat</b> — ruscha yozing (yoki oddiy salom bering), Anna darajangizga mos javob beradi va xatolarni muloyim tuzatadi.",
		"fix":       "✍️ <b>Xato tekshirish</b> — ruscha gap yozing, AI grammatik xatolarni o‘zbekcha tushuntirib to‘g‘rilaydi.",
		"translate": "🌐 <b>Aqlli tarjima</b> — o‘zbekcha yoki ruscha gap yozing, urg‘u va misollar bilan tarjima olasiz.",
	}[mode]

	text := fmt.Sprintf(
		"🤖 <b>AI Repetitor</b> (Daraja: <b>%s</b>)\n\n%s\n\n<i>Shunchaki matn yozib yuboring!</i>",
		telegram.EscapeHTML(user.Level), modeDesc,
	)
	r.editOrSend(ctx, chatID, messageID, text, r.tutorMarkup(mode))
}

func (r *Router) tutorMarkup(activeMode string) *telegram.InlineKeyboardMarkup {
	tab := func(m, label string) string {
		if m == activeMode {
			return "• " + label + " •"
		}
		return label
	}
	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{
				{Text: tab("chat", "💬 Suhbat"), CallbackData: "ai:mode:chat"},
				{Text: tab("fix", "✍️ Tekshiruv"), CallbackData: "ai:mode:fix"},
				{Text: tab("translate", "🌐 Tarjima"), CallbackData: "ai:mode:translate"},
			},
			{
				{Text: "🧹 Tarixni tozalash", CallbackData: "ai:clear:" + activeMode},
				{Text: "🚪 Chiqish", CallbackData: "menu:home"},
			},
		},
	}
}

func (r *Router) enterPronounceMode(ctx context.Context, chatID, messageID int64, user db.User, drillIdx int) {
	_ = r.store.SetAIMode(ctx, user.TelegramID, "pronounce")

	drills := r.catalog.DrillsByLevel[user.Level]
	if len(drills) == 0 {
		drills = r.catalog.PronunciationDrills
	}
	if len(drills) == 0 {
		r.editOrSend(ctx, chatID, messageID, "Talaffuz mashqlari topilmadi.", r.backHomeMarkup())
		return
	}
	if drillIdx < 0 {
		drillIdx = 0
	}
	drillIdx = drillIdx % len(drills)
	d := drills[drillIdx]

	r.drillState.Set(user.TelegramID, d.Ru)

	aiNote := "🎙 <b>Telegram mikrofonini bosib ovozli xabar yuboring</b> — AI talaffuzingizni 10 ballik tizimda tekshiradi!"
	if !r.gemini.IsEnabled() {
		aiNote = "ℹ️ <i>AI ovoz tahlili uchun serverda GEMINI_API_KEY kerak.</i>"
	}

	text := fmt.Sprintf(
		"🎙 <b>Talaffuz mashqi (%s · %d/%d)</b>\n\n"+
			"🇷🇺 <b>%s</b>\n"+
			"🇺🇿 <i>%s</i>\n\n"+
			"💡 <b>Diqqat:</b> %s\n\n"+
			"%s",
		telegram.EscapeHTML(d.Level), drillIdx+1, len(drills),
		telegram.EscapeHTML(d.Stress),
		telegram.EscapeHTML(d.Uz),
		telegram.EscapeHTML(d.FocusTipUz),
		aiNote,
	)

	nextIdx := (drillIdx + 1) % len(drills)
	markup := &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{
				{Text: "🔊 Namuna tinglash", CallbackData: fmt.Sprintf("ai:drill_audio:%s:%d", d.Level, drillIdx)},
				{Text: "⏭ Boshqa ibora", CallbackData: fmt.Sprintf("ai:drill:%d", nextIdx)},
			},
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	}
	r.editOrSend(ctx, chatID, messageID, text, markup)
}

func (r *Router) handleAICallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "mode":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) >= 3 {
			r.enterTutorMode(ctx, chatID, messageID, user, parts[2])
		}
	case "clear":
		if len(parts) >= 3 {
			_ = r.store.ClearAIMessages(ctx, user.TelegramID, parts[2])
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Suhbat tarixi tozalandi 🧹")
	case "drill":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		idx := 0
		if len(parts) >= 3 {
			idx, _ = strconv.Atoi(parts[2])
		}
		r.enterPronounceMode(ctx, chatID, messageID, user, idx)
	case "drill_audio":
		if !r.tts.IsEnabled() {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio uchun GEMINI_API_KEY kerak")
			return
		}
		if len(parts) < 4 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		lvl := parts[2]
		idx, _ := strconv.Atoi(parts[3])
		d, ok := r.getDrill(lvl, idx)
		if !ok {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Ibora topilmadi")
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio tayyorlanmoqda...")
		_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")
		wav, err := r.tts.GetOrSynthesize(ctx, d.Ru)
		if err != nil {
			r.logger.Warn("drill tts failed", "err", err)
			_, _ = r.tg.SendMessage(ctx, chatID, "Audio xatosi: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
			return
		}
		_ = r.tg.SendAudio(ctx, chatID, d.ID+".wav", wav, d.Ru, "🔊 <b>"+telegram.EscapeHTML(d.Stress)+"</b>")
	case "speak_last":
		if !r.tts.IsEnabled() {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "TTS o‘chiq")
			return
		}
		txt, err := r.store.LatestAIModelReply(ctx, user.TelegramID)
		if err != nil || txt == "" {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Matn topilmadi")
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Ovoz tayyorlanmoqda...")
		_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")
		wav, err := r.tts.GetOrSynthesize(ctx, extractRussianForTTS(txt))
		if err != nil {
			r.logger.Warn("speak_last tts failed", "err", err)
			_, _ = r.tg.SendMessage(ctx, chatID, "Audio xatosi: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
			return
		}
		_ = r.tg.SendAudio(ctx, chatID, "tutor_reply.wav", wav, "AI Repetitor", "")
	}
}

func (r *Router) handleAITextMessage(ctx context.Context, user db.User, chatID int64, text string) {
	if !r.gemini.IsEnabled() {
		_, _ = r.tg.SendMessage(ctx, chatID, "AI Repetitor o‘chiq (GEMINI_API_KEY sozlanmagan). Asosiy menyu: /start", nil)
		return
	}
	chargedAt := time.Now()
	allowed, remaining, err := r.store.CheckAndIncrementAIRateLimit(ctx, user.TelegramID, r.aiLimit, chargedAt)
	if err != nil {
		_, _ = r.tg.SendMessage(ctx, chatID, "Xatolik yuz berdi.", nil)
		return
	}
	if !allowed {
		_, _ = r.tg.SendMessage(ctx, chatID, fmt.Sprintf("Bugungi AI so‘rovlar limitingiz (%d ta) tugadi. Ertaga yana davom eting!", r.aiLimit), nil)
		return
	}

	stopTyping := r.startTypingLoop(ctx, chatID)
	defer stopTyping()

	historyRows, _ := r.store.ListAIMessages(ctx, user.TelegramID, user.AIMode, 12)
	history := make([]ai.ChatMessage, 0, len(historyRows))
	for _, h := range historyRows {
		history = append(history, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}

	reply, err := r.gemini.Chat(ctx, user.AIMode, user.Level, history, text)
	if err != nil {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		r.logger.Warn("gemini chat failed", "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
		return
	}

	_ = r.store.AddAIMessage(ctx, user.TelegramID, user.AIMode, "user", text)
	_ = r.store.AddAIMessage(ctx, user.TelegramID, user.AIMode, "model", reply)
	_, _ = r.store.AddXPAndUpdateStreak(ctx, user.TelegramID, 5, 0, 0, time.Now())

	formatted := telegram.FormatAITextHTML(reply) + fmt.Sprintf("\n\n<i>+5 XP · Bugungi AI limit: %d qoldi</i>", remaining)
	var rows [][]telegram.InlineKeyboardButton
	if r.tts.IsEnabled() {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: "🔊 Javobni tinglash", CallbackData: "ai:speak_last"},
			{Text: "🚪 Menyuga qaytish", CallbackData: "menu:home"},
		})
	} else {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: "🚪 Menyuga qaytish", CallbackData: "menu:home"},
		})
	}

	_, _ = r.tg.SendMessage(ctx, chatID, formatted, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleVoiceMessage(ctx context.Context, user db.User, msg *telegram.Message) {
	if isRolePlayMode(user.AIMode) {
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID,
			"🎭 Rol o‘yinida javobingizni matn bilan yozing. Talaffuzni tekshirish uchun: /pronounce", nil)
		return
	}
	if !r.gemini.IsEnabled() {
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, "Ovozli talaffuz tahlili uchun GEMINI_API_KEY sozlanmagan.", nil)
		return
	}

	var fileID, mimeType string
	var fileSize int64
	if msg.Voice != nil {
		fileID = msg.Voice.FileID
		mimeType = msg.Voice.MimeType
		fileSize = msg.Voice.FileSize
	} else if msg.Audio != nil {
		fileID = msg.Audio.FileID
		mimeType = msg.Audio.MimeType
		fileSize = msg.Audio.FileSize
	}
	if fileID == "" {
		return
	}
	const maxVoiceBytes = 4 * 1024 * 1024
	if fileSize > maxVoiceBytes {
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, "Ovozli xabar juda katta (maksimum 4 MB). Qisqaroq yozib yuboring.", nil)
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := r.store.CheckAndIncrementAIRateLimit(ctx, user.TelegramID, r.aiLimit, chargedAt)
	if err != nil {
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, "Xatolik yuz berdi.", nil)
		return
	}
	if !allowed {
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, fmt.Sprintf("Bugungi AI limiti (%d ta) tugadi.", r.aiLimit), nil)
		return
	}

	stopTyping := r.startTypingLoop(ctx, msg.Chat.ID)
	defer stopTyping()
	tgFile, err := r.tg.GetFile(ctx, fileID)
	if err != nil || tgFile.FilePath == "" {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, "Ovozli faylni yuklab bo‘lmadi.", nil)
		return
	}
	audioBytes, err := r.tg.DownloadFile(ctx, tgFile.FilePath, maxVoiceBytes)
	if err != nil {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, "Ovozli faylni o‘qishda xatolik.", nil)
		return
	}

	targetPhrase, _ := r.drillState.Get(user.TelegramID)

	eval, err := r.gemini.EvaluatePronunciation(ctx, user.Level, targetPhrase, audioBytes, mimeType)
	if err != nil {
		r.refundAI(ctx, user.TelegramID, chargedAt)
		r.logger.Warn("gemini pronunciation eval failed", "err", err)
		_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
		return
	}
	_, _ = r.store.AddXPAndUpdateStreak(ctx, user.TelegramID, 15, 0, 0, time.Now())

	out := "🎙 <b>Talaffuz tahlili:</b>\n\n" +
		telegram.FormatAITextHTML(eval) +
		fmt.Sprintf("\n\n<i>+15 XP · Bugungi AI limit: %d qoldi</i>", remaining)
	_, _ = r.tg.SendMessage(ctx, msg.Chat.ID, out, nil)
}

// refundAI gives the AI quota back after a failed call, on a fresh context because ctx may have expired.
func (r *Router) refundAI(ctx context.Context, telegramID int64, at time.Time) {
	refundCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := r.store.RefundAIRequest(refundCtx, telegramID, at); err != nil {
		r.logger.Warn("ai quota refund failed", "err", err)
	}
}

func (r *Router) startTypingLoop(ctx context.Context, chatID int64) func() {
	_ = r.tg.SendChatAction(ctx, chatID, "typing")
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = r.tg.SendChatAction(ctx, chatID, "typing")
			}
		}
	}()
	return func() {
		select {
		case <-done:
		default:
			close(done)
		}
	}
}

func extractRussianForTTS(s string) string {
	cleaned := strings.NewReplacer("*", "", "`", "", "_", "").Replace(strings.TrimSpace(s))
	lines := strings.Split(cleaned, "\n")
	var kept []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "💡") { // 💡 marks a correction note, not the reply itself
			continue
		}
		var cyr, lat int
		for _, r := range line {
			if unicode.Is(unicode.Cyrillic, r) {
				cyr++
			} else if unicode.Is(unicode.Latin, r) {
				lat++
			}
		}
		if cyr > 0 && cyr >= lat {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		return cleaned
	}
	return strings.Join(kept, " ")
}

func (r *Router) getDrill(level string, idx int) (curriculum.PronunciationDrill, bool) {
	list := r.catalog.DrillsByLevel[level]
	if len(list) == 0 {
		list = r.catalog.PronunciationDrills
	}
	if len(list) == 0 || idx < 0 || idx >= len(list) {
		return curriculum.PronunciationDrill{}, false
	}
	return list[idx], true
}
