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

func (r *Router) sendLessonsMenu(ctx context.Context, chatID, messageID int64, user db.User, level string) {
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = user.Level
	}
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = "A1"
	}

	completedIDs, _ := r.store.ListCompletedLessons(ctx, user.TelegramID)
	doneSet := make(map[string]bool, len(completedIDs))
	for _, id := range completedIDs {
		doneSet[id] = true
	}

	lessons := r.catalog.LessonsByLevel[level]
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📚 <b>Rus tili darslari — %s daraja</b>\n\n", level))
	sb.WriteString("Darsni tanlang (✅ — tugatilgan):\n")

	var rows [][]telegram.InlineKeyboardButton
	rows = append(rows, []telegram.InlineKeyboardButton{
		{Text: levelTabLabel("A1", level), CallbackData: "lvl:A1"},
		{Text: levelTabLabel("A2", level), CallbackData: "lvl:A2"},
		{Text: levelTabLabel("B1", level), CallbackData: "lvl:B1"},
		{Text: levelTabLabel("B2", level), CallbackData: "lvl:B2"},
	})

	for _, l := range lessons {
		icon := "📖"
		if doneSet[l.ID] {
			icon = "✅"
		}
		sb.WriteString(fmt.Sprintf("\n%s <b>%d. %s</b> (+%d XP)", icon, l.Order, telegram.EscapeHTML(l.TitleUz), l.XPReward))
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: fmt.Sprintf("%s %d. %s", icon, l.Order, l.TitleUz), CallbackData: "lesson:view:" + l.ID},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{
		{Text: "🏠 Bosh menyu", CallbackData: "menu:home"},
	})

	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleLessonCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 3 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	action := parts[1]
	lessonID := parts[2]
	lesson, ok := r.catalog.LessonByID[lessonID]
	if !ok {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Dars topilmadi")
		return
	}

	switch action {
	case "view":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.renderLesson(ctx, chatID, messageID, user, lesson)

	case "complete":
		newly, updatedUser, err := r.store.CompleteLesson(ctx, user.TelegramID, lesson.ID, lesson.XPReward, time.Now())
		if err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Saqlashda xatolik")
			return
		}
		if newly {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, fmt.Sprintf("Tabriklaymiz! +%d XP qo‘shildi 🎉", lesson.XPReward))
		} else {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu dars avval yakunlangan ✅")
		}
		r.renderLesson(ctx, chatID, messageID, updatedUser, lesson)

	case "audio":
		if !r.tts.IsEnabled() {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio uchun GEMINI_API_KEY sozlanmagan (Mini Ilovada brauzer ovozi ishlaydi)")
			return
		}
		idx := 0
		if len(parts) >= 4 {
			if n, err := strconv.Atoi(parts[3]); err == nil && n >= 0 {
				idx = n
			}
		}
		if len(lesson.PracticePhrases) == 0 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio iboralar topilmadi")
			return
		}
		if idx >= len(lesson.PracticePhrases) {
			idx = 0
		}
		phrase := lesson.PracticePhrases[idx]
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio tayyorlanmoqda...")
		_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")

		wav, err := r.tts.GetOrSynthesize(ctx, phrase.Ru)
		if err != nil {
			r.logger.Warn("lesson tts failed", "lesson_id", lesson.ID, "err", err)
			_, _ = r.tg.SendMessage(ctx, chatID, "Audio yaratishda xatolik: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
			return
		}
		caption := fmt.Sprintf("🔊 <b>%s</b>\n🇺🇿 %s", telegram.EscapeHTML(phrase.Stress), telegram.EscapeHTML(phrase.Uz))
		_ = r.tg.SendAudio(ctx, chatID, lesson.ID+".wav", wav, phrase.Ru, caption)
	}
}

func (r *Router) renderLesson(ctx context.Context, chatID, messageID int64, user db.User, lesson curriculum.Lesson) {
	completedIDs, _ := r.store.ListCompletedLessons(ctx, user.TelegramID)
	isDone := false
	for _, id := range completedIDs {
		if id == lesson.ID {
			isDone = true
			break
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📘 <b>%s (%s)</b>\n<i>%s</i>\n\n",
		telegram.EscapeHTML(lesson.TitleUz), lesson.Level, telegram.EscapeHTML(lesson.TitleRu)))
	sb.WriteString(telegram.EscapeHTML(lesson.SummaryUz) + "\n")

	for _, sec := range lesson.GrammarSections {
		sb.WriteString("\n<b>" + telegram.EscapeHTML(sec.Heading) + "</b>\n")
		sb.WriteString(telegram.EscapeHTML(sec.ExplanationUz) + "\n")
		for _, ex := range sec.Examples {
			sb.WriteString(fmt.Sprintf("• <b>%s</b> <i>[%s]</i> — %s\n",
				telegram.EscapeHTML(ex.Stress), telegram.EscapeHTML(ex.Phonetic), telegram.EscapeHTML(ex.Uz)))
		}
	}

	if len(lesson.Dialogue) > 0 {
		sb.WriteString("\n💬 <b>Qisqa dialog:</b>\n")
		for _, d := range lesson.Dialogue {
			sb.WriteString(fmt.Sprintf("— <b>%s:</b> %s\n  <i>(%s)</i>\n",
				telegram.EscapeHTML(d.Speaker), telegram.EscapeHTML(d.Ru), telegram.EscapeHTML(d.Uz)))
		}
	}

	var rows [][]telegram.InlineKeyboardButton
	if len(lesson.PracticePhrases) > 0 {
		var audioRow []telegram.InlineKeyboardButton
		for i := range lesson.PracticePhrases {
			if i >= 3 {
				break
			}
			audioRow = append(audioRow, telegram.InlineKeyboardButton{
				Text:         fmt.Sprintf("🔊 Ibora %d", i+1),
				CallbackData: fmt.Sprintf("lesson:audio:%s:%d", lesson.ID, i),
			})
		}
		rows = append(rows, audioRow)
	}

	completeLabel := fmt.Sprintf("✅ Darsni yakunlash (+%d XP)", lesson.XPReward)
	if isDone {
		completeLabel = "✅ Yakunlangan"
	}
	rows = append(rows,
		[]telegram.InlineKeyboardButton{
			{Text: completeLabel, CallbackData: "lesson:complete:" + lesson.ID},
		},
		[]telegram.InlineKeyboardButton{
			{Text: "⬅️ Darslar ro‘yxati", CallbackData: "lvl:" + lesson.Level},
			{Text: "🏠 Bosh menyu", CallbackData: "menu:home"},
		},
	)

	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func levelTabLabel(lvl, active string) string {
	if lvl == active {
		return "• " + lvl + " •"
	}
	return lvl
}
