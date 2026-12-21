package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

func (r *Router) sendStoriesMenu(ctx context.Context, chatID, messageID int64, user db.User, level string) {
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = user.Level
	}
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = "A1"
	}
	doneIDs, _ := r.store.ListCompletedStories(ctx, user.TelegramID)
	doneSet := make(map[string]bool, len(doneIDs))
	for _, id := range doneIDs {
		doneSet[id] = true
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "📖 <b>Qisqa hikoyalar — %s daraja</b>\n\nO‘qing, tinglang, yangi so‘zlarni o‘rganing va tushunish savollariga javob bering:\n", level)
	var rows [][]telegram.InlineKeyboardButton
	rows = append(rows, []telegram.InlineKeyboardButton{
		{Text: levelTabLabel("A1", level), CallbackData: "story:lvl:A1"},
		{Text: levelTabLabel("A2", level), CallbackData: "story:lvl:A2"},
		{Text: levelTabLabel("B1", level), CallbackData: "story:lvl:B1"},
		{Text: levelTabLabel("B2", level), CallbackData: "story:lvl:B2"},
	})
	for _, st := range r.catalog.StoriesByLevel[level] {
		icon := st.Emoji
		if doneSet[st.ID] {
			icon = "✅"
		}
		fmt.Fprintf(&sb, "\n%s <b>%s</b> — <i>%s</i> (+%d XP)", icon, telegram.EscapeHTML(st.TitleUz), telegram.EscapeHTML(st.TitleRu), st.XPReward)
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: fmt.Sprintf("%s %s", icon, st.TitleUz), CallbackData: "story:read:" + st.ID + ":0"},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) renderStory(ctx context.Context, chatID, messageID int64, st curriculum.Story, showUz bool) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s <b>%s</b> (%s)\n<i>%s</i>\n\n", st.Emoji, telegram.EscapeHTML(st.TitleUz), st.Level, telegram.EscapeHTML(st.TitleRu))
	for _, p := range st.Paragraphs {
		sb.WriteString(telegram.EscapeHTML(p.Stress) + "\n")
		if showUz {
			sb.WriteString("<i>🇺🇿 " + telegram.EscapeHTML(p.Uz) + "</i>\n")
		}
		sb.WriteString("\n")
	}
	if len(st.Glossary) > 0 {
		sb.WriteString("📚 <b>Muhim so‘zlar:</b>\n")
		for _, g := range st.Glossary {
			fmt.Fprintf(&sb, "• <b>%s</b> — %s\n", telegram.EscapeHTML(g.Stress), telegram.EscapeHTML(g.Uz))
		}
	}
	toggleText := "🇺🇿 Tarjimani ko‘rsatish"
	toggleFlag := "1"
	if showUz {
		toggleText = "🙈 Tarjimani yashirish"
		toggleFlag = "0"
	}
	rows := [][]telegram.InlineKeyboardButton{
		{{Text: toggleText, CallbackData: fmt.Sprintf("story:read:%s:%s", st.ID, toggleFlag)}},
	}
	if r.tts.IsEnabled() {
		rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🔊 To‘liq tinglash", CallbackData: "story:audio:" + st.ID}})
	}
	rows = append(rows,
		[]telegram.InlineKeyboardButton{{Text: "📝 Tushunish savollari (3)", CallbackData: fmt.Sprintf("story:q:%s:0:0", st.ID)}},
		[]telegram.InlineKeyboardButton{{Text: "⬅️ Hikoyalar", CallbackData: "story:lvl:" + st.Level}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	)
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleStoryCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "lvl":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		lvl := user.Level
		if len(parts) >= 3 {
			lvl = parts[2]
		}
		r.sendStoriesMenu(ctx, chatID, messageID, user, lvl)
	case "read":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) < 3 {
			return
		}
		st, ok := r.catalog.StoryByID[parts[2]]
		if !ok {
			return
		}
		showUz := len(parts) >= 4 && parts[3] == "1"
		r.renderStory(ctx, chatID, messageID, st, showUz)
	case "audio":
		if !r.tts.IsEnabled() {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio o‘chiq")
			return
		}
		if len(parts) < 3 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		st, ok := r.catalog.StoryByID[parts[2]]
		if !ok {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Hikoya topilmadi")
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio tayyorlanmoqda...")
		_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")
		lines := make([]string, 0, len(st.Paragraphs))
		for _, p := range st.Paragraphs {
			lines = append(lines, p.Ru)
		}
		wav, err := r.tts.GetOrSynthesizeDialogue(ctx, "story_"+st.ID, lines)
		if err != nil {
			r.logger.Warn("story tts failed", "story_id", st.ID, "err", err)
			_, _ = r.tg.SendMessage(ctx, chatID, "Audio xatosi: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
			return
		}
		_ = r.tg.SendAudio(ctx, chatID, st.ID+".wav", wav, st.TitleRu, st.Emoji+" <b>"+telegram.EscapeHTML(st.TitleUz)+"</b>")
	case "q":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) < 5 {
			return
		}
		st, ok := r.catalog.StoryByID[parts[2]]
		if !ok {
			return
		}
		qIdx, _ := strconv.Atoi(parts[3])
		score, _ := strconv.Atoi(parts[4])
		if qIdx >= len(st.Questions) {
			newly, updated, err := r.store.CompleteStory(ctx, user.TelegramID, st.ID, score, len(st.Questions), st.XPReward, time.Now())
			xp := 0
			if err == nil && newly {
				xp = st.XPReward
			}
			text := fmt.Sprintf("🏁 <b>Hikoya yakunlandi!</b>\n%s <b>%s</b>\n\n✅ Natija: <b>%d / %d</b>\n⭐ Qo‘shilgan XP: <b>+%d XP</b>\n🔥 Streak: <b>%d kun</b>",
				st.Emoji, telegram.EscapeHTML(st.TitleUz), score, len(st.Questions), xp, updated.CurrentStreak(time.Now()))
			r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{
				InlineKeyboard: [][]telegram.InlineKeyboardButton{
					{{Text: "📖 Hikoyalar", CallbackData: "story:lvl:" + st.Level}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
				},
			})
			return
		}
		q := st.Questions[qIdx]
		var rows [][]telegram.InlineKeyboardButton
		for i, opt := range q.Options {
			nextScore := score
			if i == q.CorrectIndex {
				nextScore++
			}
			rows = append(rows, []telegram.InlineKeyboardButton{{
				Text:         opt,
				CallbackData: fmt.Sprintf("story:q:%s:%d:%d", st.ID, qIdx+1, nextScore),
			}})
		}
		rows = append(rows, []telegram.InlineKeyboardButton{{Text: "⬅️ Matnga qaytish", CallbackData: fmt.Sprintf("story:read:%s:0", st.ID)}})
		text := fmt.Sprintf("📝 <b>Savol %d / %d</b>\n%s\n\n%s", qIdx+1, len(st.Questions), telegram.EscapeHTML(st.TitleUz), telegram.EscapeHTML(q.PromptUz))
		r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
	}
}
