package bot

import (
	"context"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const duelXPPerCorrect = 8

// SetBotUsername records the bot's public Telegram @username for shareable referral and duel links.
func (r *Router) SetBotUsername(username string) {
	r.botUsername = strings.TrimPrefix(strings.TrimSpace(username), "@")
}

// BotUsername returns the cached Telegram @username (without "@").
func (r *Router) BotUsername() string {
	return r.botUsername
}

func (r *Router) createAndStartDuel(ctx context.Context, chatID, messageID int64, user db.User) {
	pool := append([]curriculum.QuizQuestion(nil), r.catalog.QuizzesByLevel[user.Level]...)
	if len(pool) < 5 {
		pool = append([]curriculum.QuizQuestion(nil), r.catalog.AllQuizzes...)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if len(pool) > 5 {
		pool = pool[:5]
	}
	qIDs := make([]string, 0, len(pool))
	for _, q := range pool {
		qIDs = append(qIDs, q.ID)
	}
	duel, err := r.store.CreateDuel(ctx, user.TelegramID, user.Level, qIDs)
	if err != nil {
		r.editOrSend(ctx, chatID, messageID, "Bellashuv yaratishda xatolik yuz berdi.", r.backHomeMarkup())
		return
	}
	r.renderDuelQuestion(ctx, chatID, messageID, duel, 0, 0)
}

func (r *Router) startExistingDuel(ctx context.Context, chatID, messageID int64, user db.User, code string) {
	duel, err := r.store.GetDuel(ctx, code)
	if err != nil {
		r.editOrSend(ctx, chatID, messageID, "Bu bellashuv topilmadi yoki eskirgan.", r.backHomeMarkup())
		return
	}
	entries, _ := r.store.ListDuelEntries(ctx, code)
	for _, e := range entries {
		if e.TelegramID == user.TelegramID {
			r.sendDuelResult(ctx, chatID, messageID, duel, e.Score, false)
			return
		}
	}
	r.renderDuelQuestion(ctx, chatID, messageID, duel, 0, 0)
}

func (r *Router) renderDuelQuestion(ctx context.Context, chatID, messageID int64, duel db.Duel, idx, score int) {
	if idx >= len(duel.QuestionIDs) {
		r.editOrSend(ctx, chatID, messageID, "Savollar tugadi.", r.backHomeMarkup())
		return
	}
	q, ok := r.catalog.QuizByID[duel.QuestionIDs[idx]]
	if !ok {
		r.editOrSend(ctx, chatID, messageID, "Savol topilmadi.", r.backHomeMarkup())
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "⚡ <b>1v1 Bellashuv (%d / %d · %s)</b>\n\n%s\n", idx+1, len(duel.QuestionIDs), duel.Level, telegram.EscapeHTML(q.PromptUz))
	if q.PromptRu != "" {
		sb.WriteString("\n<b>" + telegram.EscapeHTML(q.PromptRu) + "</b>\n")
	}
	var rows [][]telegram.InlineKeyboardButton
	for i, opt := range q.Options {
		nextScore := score
		if i == q.CorrectIndex {
			nextScore++
		}
		rows = append(rows, []telegram.InlineKeyboardButton{{
			Text:         opt,
			CallbackData: fmt.Sprintf("duel:ans:%s:%d:%d", duel.Code, idx+1, nextScore),
		}})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "❌ Bekor qilish", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) sendDuelResult(ctx context.Context, chatID, messageID int64, duel db.Duel, score int, newlyRecorded bool) {
	entries, _ := r.store.ListDuelEntries(ctx, duel.Code)
	var sb strings.Builder
	fmt.Fprintf(&sb, "⚡ <b>1v1 Bellashuv natijalari</b> (kod: <code>%s</code>)\n\n", telegram.EscapeHTML(duel.Code))
	if newlyRecorded {
		fmt.Fprintf(&sb, "✅ Sizning natijangiz: <b>%d / %d</b> (+%d XP)\n\n", score, len(duel.QuestionIDs), score*duelXPPerCorrect)
	}
	sb.WriteString("🏆 <b>Ishtirokchilar:</b>\n")
	for i, e := range entries {
		medal := fmt.Sprintf("%d.", i+1)
		switch i {
		case 0:
			medal = "🥇"
		case 1:
			medal = "🥈"
		case 2:
			medal = "🥉"
		}
		fmt.Fprintf(&sb, "%s <b>%s</b> — %d / %d\n", medal, telegram.EscapeHTML(e.FirstName), e.Score, e.Total)
	}
	if r.botUsername != "" {
		link := fmt.Sprintf("https://t.me/%s?start=duel_%s", r.botUsername, duel.Code)
		fmt.Fprintf(&sb, "\n📨 Do‘stingizni chaqirish uchun havolani yuboring:\n%s", link)
	}
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{{Text: "🔄 Yangilash", CallbackData: "duel:board:" + duel.Code}},
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	})
}

func (r *Router) handleDuelCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "new":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.createAndStartDuel(ctx, chatID, messageID, user)
	case "board":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Yangilandi")
		if len(parts) < 3 {
			return
		}
		if duel, err := r.store.GetDuel(ctx, parts[2]); err == nil {
			r.sendDuelResult(ctx, chatID, messageID, duel, 0, false)
		}
	case "ans":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) < 5 {
			return
		}
		duel, err := r.store.GetDuel(ctx, parts[2])
		if err != nil {
			r.editOrSend(ctx, chatID, messageID, "Bellashuv topilmadi.", r.backHomeMarkup())
			return
		}
		nextIdx, _ := strconv.Atoi(parts[3])
		score, _ := strconv.Atoi(parts[4])
		if nextIdx >= len(duel.QuestionIDs) {
			recorded, _, _ := r.store.RecordDuelEntry(ctx, duel.Code, user.TelegramID, user.FirstName, score, len(duel.QuestionIDs), score*duelXPPerCorrect, time.Now())
			r.sendDuelResult(ctx, chatID, messageID, duel, score, recorded)
			return
		}
		r.renderDuelQuestion(ctx, chatID, messageID, duel, nextIdx, score)
	}
}
