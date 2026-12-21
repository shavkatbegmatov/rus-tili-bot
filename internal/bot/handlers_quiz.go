package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

type activeQuizSession struct {
	Type        string   `json:"type"` // "daily", "placement", or "mistakes"
	QuestionIDs []string `json:"question_ids"`
	Index       int      `json:"index"`
	Score       int      `json:"score"`
}

func (r *Router) startQuiz(ctx context.Context, chatID, messageID int64, user db.User, quizType string) {
	var qIDs []string
	if quizType == "placement" {
		for _, q := range r.catalog.PlacementQuestions {
			qIDs = append(qIDs, q.ID)
		}
	} else if quizType == "mistakes" {
		ids, err := r.store.ListQuizMistakes(ctx, user.TelegramID, 10)
		if err != nil {
			r.logger.Warn("list quiz mistakes failed", "err", err)
		}
		for _, id := range ids {
			if _, ok := r.catalog.QuizByID[id]; ok {
				qIDs = append(qIDs, id)
			}
		}
		if len(qIDs) == 0 {
			r.editOrSend(ctx, chatID, messageID, "🎉 Hozircha qayta yechish uchun xato savollar yo‘q!", r.backHomeMarkup())
			return
		}
	} else {
		pool := append([]curriculum.QuizQuestion(nil), r.catalog.QuizzesByLevel[user.Level]...)
		if len(pool) < 5 {
			pool = append([]curriculum.QuizQuestion(nil), r.catalog.AllQuizzes...)
		}
		rng := rand.New(rand.NewSource(time.Now().UnixNano()))
		rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		limit := 5
		if len(pool) < limit {
			limit = len(pool)
		}
		for i := 0; i < limit; i++ {
			qIDs = append(qIDs, pool[i].ID)
		}
	}

	if len(qIDs) == 0 {
		r.editOrSend(ctx, chatID, messageID, "Test savollari topilmadi.", r.backHomeMarkup())
		return
	}

	sess := activeQuizSession{
		Type:        quizType,
		QuestionIDs: qIDs,
		Index:       0,
		Score:       0,
	}
	raw, _ := json.Marshal(sess)
	if err := r.store.SaveQuizSession(ctx, user.TelegramID, string(raw)); err != nil {
		r.editOrSend(ctx, chatID, messageID, "Testni boshlashda xatolik.", r.backHomeMarkup())
		return
	}
	r.renderQuizQuestion(ctx, chatID, messageID, sess)
}

func (r *Router) renderQuizQuestion(ctx context.Context, chatID, messageID int64, sess activeQuizSession) {
	qID := sess.QuestionIDs[sess.Index]
	q, ok := r.catalog.QuizByID[qID]
	if !ok {
		r.editOrSend(ctx, chatID, messageID, "Savol topilmadi.", r.backHomeMarkup())
		return
	}

	title := "🎯 Kunlik test"
	if sess.Type == "placement" {
		title = "🧭 Daraja aniqlash testi"
	} else if sess.Type == "mistakes" {
		title = "🔁 Xatolar ustida ishlash"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s (%d / %d · %s)\n\n", title, sess.Index+1, len(sess.QuestionIDs), q.Level))
	sb.WriteString(telegram.EscapeHTML(q.PromptUz) + "\n")
	if q.PromptRu != "" {
		sb.WriteString("\n<b>" + telegram.EscapeHTML(q.PromptRu) + "</b>\n")
	}

	var rows [][]telegram.InlineKeyboardButton
	letters := []string{"A", "B", "C", "D"}
	for i, opt := range q.Options {
		prefix := fmt.Sprintf("%d.", i+1)
		if i < len(letters) {
			prefix = letters[i] + ")"
		}
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: fmt.Sprintf("%s %s", prefix, opt), CallbackData: fmt.Sprintf("quiz:ans:%d:%d", sess.Index, i)},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{
		{Text: "❌ Bekor qilish", CallbackData: "menu:home"},
	})

	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleQuizCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	if parts[1] == "mistakes" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.startQuiz(ctx, chatID, messageID, user, "mistakes")
		return
	}
	raw, err := r.store.GetQuizSession(ctx, user.TelegramID)
	if err != nil || raw == "" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Faol test topilmadi")
		r.editOrSend(ctx, chatID, messageID, "Test sessiyasi yakunlangan. Yangi test boshlash uchun /quiz bosing.", r.backHomeMarkup())
		return
	}
	var sess activeQuizSession
	if err := json.Unmarshal([]byte(raw), &sess); err != nil {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Sessiya xatosi")
		return
	}

	switch parts[1] {
	case "next":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if sess.Index >= len(sess.QuestionIDs) {
			r.finishQuiz(ctx, chatID, messageID, user, sess)
			return
		}
		r.renderQuizQuestion(ctx, chatID, messageID, sess)

	case "ans":
		if len(parts) < 4 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		qIdx, err1 := strconv.Atoi(parts[2])
		optIdx, err2 := strconv.Atoi(parts[3])
		if err1 != nil || err2 != nil || qIdx != sess.Index || qIdx >= len(sess.QuestionIDs) {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
			return
		}

		q, ok := r.catalog.QuizByID[sess.QuestionIDs[qIdx]]
		if !ok {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Savol topilmadi")
			return
		}

		correct := optIdx == q.CorrectIndex
		if correct {
			sess.Score++
		}
		sess.Index++

		// Compare-and-swap: a second tap on the same question (handled by another worker) loses.
		updatedRaw, _ := json.Marshal(sess)
		swapped, err := r.store.UpdateQuizSession(ctx, user.TelegramID, raw, string(updatedRaw))
		if err != nil || !swapped {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
			return
		}
		_ = r.store.RecordQuizMistakes(ctx, user.TelegramID, []db.QuizMistakeResult{{QuestionID: q.ID, Correct: correct}}, time.Now())
		if correct {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "✅ To‘g‘ri!")
		} else {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "❌ Noto‘g‘ri")
		}

		statusLine := "✅ <b>To‘g‘ri javob!</b>"
		if !correct {
			correctText := ""
			if q.CorrectIndex >= 0 && q.CorrectIndex < len(q.Options) {
				correctText = q.Options[q.CorrectIndex]
			}
			statusLine = fmt.Sprintf("❌ <b>Noto‘g‘ri.</b> To‘g‘ri javob: <b>%s</b>", telegram.EscapeHTML(correctText))
		}

		var sb strings.Builder
		sb.WriteString(statusLine + "\n\n")
		sb.WriteString("💡 <b>Izoh:</b> " + telegram.EscapeHTML(q.ExplanationUz))

		btnText := "Keyingi savol ➡️"
		if sess.Index >= len(sess.QuestionIDs) {
			btnText = "Natijani ko‘rish 🏁"
		}
		markup := &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{
				{{Text: btnText, CallbackData: "quiz:next"}},
			},
		}
		r.editOrSend(ctx, chatID, messageID, sb.String(), markup)
	}
}

func (r *Router) finishQuiz(ctx context.Context, chatID, messageID int64, user db.User, sess activeQuizSession) {
	// Only the press that actually deletes the session may record and reward the quiz.
	if deleted, err := r.store.DeleteQuizSession(ctx, user.TelegramID); err != nil || !deleted {
		return
	}
	total := len(sess.QuestionIDs)
	now := time.Now()

	dailyToday, _ := r.store.CountQuizAttemptsToday(ctx, user.TelegramID, "daily", now)
	xpEarned := QuizXP(sess.Type, sess.Score, user.PlacementDone, dailyToday)

	updatedUser, err := r.store.RecordQuizAttempt(ctx, user.TelegramID, sess.Type, sess.Score, total, xpEarned, now)
	if err == nil {
		user = updatedUser
	}

	var sb strings.Builder
	if sess.Type == "placement" {
		newLevel := ComputePlacementLevel(sess.Score, total)
		_ = r.store.SetUserLevel(ctx, user.TelegramID, newLevel, true)
		sb.WriteString(fmt.Sprintf(
			"🧭 <b>Daraja testi yakunlandi!</b>\n\n"+
				"✅ To‘g‘ri javoblar: <b>%d / %d</b>\n"+
				"🎓 Sizning darajangiz: <b>%s</b>\n"+
				"⭐ Qo‘shilgan XP: <b>+%d XP</b>\n\n"+
				"Endi darslar va so‘z kartochkalari avtomatik ravishda <b>%s</b> darajasiga moslandi!",
			sess.Score, total, newLevel, xpEarned, newLevel,
		))
	} else {
		sb.WriteString(fmt.Sprintf(
			"🏁 <b>Kunlik test yakunlandi!</b>\n\n"+
				"✅ Natija: <b>%d / %d</b>\n"+
				"⭐ Qo‘shilgan XP: <b>+%d XP</b>\n"+
				"🔥 Streak: <b>%d kun</b>",
			sess.Score, total, xpEarned, user.StreakDays,
		))
	}
	if xpEarned == 0 {
		sb.WriteString("\n\n<i>" + telegram.EscapeHTML(QuizNoXPNoteUz) + "</i>")
	}

	var rows [][]telegram.InlineKeyboardButton
	if mCount, _ := r.store.CountQuizMistakes(ctx, user.TelegramID); mCount > 0 {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: fmt.Sprintf("🔁 Xatolarimni yechish (%d)", mCount), CallbackData: "quiz:mistakes"},
		})
	}
	rows = append(rows,
		[]telegram.InlineKeyboardButton{
			{Text: "📚 Darslarga o‘tish", CallbackData: "menu:lessons"},
			{Text: "🃏 So‘z yodlash", CallbackData: "menu:words"},
		},
		[]telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	)
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
	r.editOrSend(ctx, chatID, messageID, sb.String(), markup)
}

// MaxRewardedDailyQuizzes caps how many quizzes per Tashkent day earn XP; later attempts are still recorded.
const MaxRewardedDailyQuizzes = 5

// QuizNoXPNoteUz explains a zero-XP quiz result to the learner.
var QuizNoXPNoteUz = fmt.Sprintf("XP daraja testi uchun faqat birinchi marta, kunlik test uchun esa kuniga %d martagacha beriladi.", MaxRewardedDailyQuizzes)

// QuizXP returns the XP for a finished quiz (shared by the bot and the Mini App): the placement
// test pays only the first time, and a daily quiz pays only while fewer than
// MaxRewardedDailyQuizzes daily quizzes were already recorded today.
func QuizXP(quizType string, score int, placementDone bool, dailyQuizzesToday int) int {
	if quizType == "placement" {
		if placementDone {
			return 0
		}
		return 30 + score*5
	}
	if dailyQuizzesToday >= MaxRewardedDailyQuizzes {
		return 0
	}
	return score*10 + 15
}

// ComputePlacementLevel maps placement score to CEFR level (A1, A2, B1, B2).
func ComputePlacementLevel(score, total int) string {
	if total <= 0 {
		return "A1"
	}
	ratio := float64(score) / float64(total)
	switch {
	case ratio >= 0.85:
		return "B2"
	case ratio >= 0.65:
		return "B1"
	case ratio >= 0.35:
		return "A2"
	default:
		return "A1"
	}
}
