package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const (
	// PracticeSessionSize is the number of items in a listening or sentence-builder session.
	PracticeSessionSize = 5
	// PracticeXPPerCorrect is the XP awarded per correct listening or sentence-builder item.
	PracticeXPPerCorrect = 5
	// MaxRewardedPracticeSessions caps rewarded listening/builder sessions per day per type.
	MaxRewardedPracticeSessions = 5
	ListenAttemptType           = "listen"
	BuilderAttemptType          = "builder"
)

// PracticeXP returns XP earned for a practice session subject to the daily session cap.
func PracticeXP(score, sessionsToday int) int {
	if sessionsToday >= MaxRewardedPracticeSessions {
		return 0
	}
	return score * PracticeXPPerCorrect
}

type listenSession struct {
	Nonce string                    `json:"nonce"`
	Items []curriculum.ListeningItem `json:"items"`
	Index int                       `json:"index"`
	Score int                       `json:"score"`
}

func (r *Router) startListeningQuiz(ctx context.Context, chatID, messageID int64, user db.User) {
	if !r.tts.IsEnabled() {
		r.editOrSend(ctx, chatID, messageID,
			"🎧 <b>Tinglab tushunish hozircha o‘chiq</b>\n\nServerda TTS (audio) sozlanmagan.", r.backHomeMarkup())
		return
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	items := r.catalog.PickListeningItems(user.Level, PracticeSessionSize, rng)
	if len(items) == 0 {
		r.editOrSend(ctx, chatID, messageID, "Tinglash mashqlari topilmadi.", r.backHomeMarkup())
		return
	}
	sess := listenSession{
		Nonce: fmt.Sprintf("%06x", rng.Intn(1<<24)),
		Items: items,
	}
	raw, _ := json.Marshal(sess)
	if err := r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", []string{string(raw)}); err != nil {
		r.editOrSend(ctx, chatID, messageID, "Mashqni boshlashda xatolik.", r.backHomeMarkup())
		return
	}
	r.renderListenQuestion(ctx, chatID, messageID, sess)
}

func (r *Router) renderListenQuestion(ctx context.Context, chatID, messageID int64, sess listenSession) {
	item := sess.Items[sess.Index]
	_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")
	wav, err := r.tts.GetOrSynthesize(ctx, item.Ru)
	if err == nil {
		_ = r.tg.SendAudio(ctx, chatID, item.ID+".wav", wav, "Tinglang", fmt.Sprintf("🎧 Savol %d / %d", sess.Index+1, len(sess.Items)))
	} else {
		r.logger.Warn("listen tts failed", "err", err)
		_, _ = r.tg.SendMessage(ctx, chatID, "Audio xatosi: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
	}

	var rows [][]telegram.InlineKeyboardButton
	for i, opt := range item.Options {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: opt, CallbackData: fmt.Sprintf("listen:ans:%s:%d:%d", sess.Nonce, sess.Index, i)},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "❌ Bekor qilish", CallbackData: "menu:home"}})
	text := fmt.Sprintf("🎧 <b>Tinglab tushunish (%d / %d)</b>\n\nYuqoridagi audioni tinglang va to‘g‘ri o‘zbekcha ma’noni tanlang 👇", sess.Index+1, len(sess.Items))
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleListenCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	if parts[1] == "start" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.startListeningQuiz(ctx, chatID, messageID, user)
		return
	}
	ids, err := r.store.TakeWebQuizSession(ctx, user.TelegramID, "tg_listen")
	if err != nil || len(ids) == 0 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu mashq yakunlangan")
		return
	}
	var sess listenSession
	if err := json.Unmarshal([]byte(ids[0]), &sess); err != nil || len(parts) < 3 || parts[2] != sess.Nonce {
		_ = r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", ids)
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu mashq yakunlangan")
		return
	}

	if parts[1] == "next" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if sess.Index >= len(sess.Items) {
			r.finishListeningQuiz(ctx, chatID, messageID, user, sess)
			return
		}
		raw, _ := json.Marshal(sess)
		_ = r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", []string{string(raw)})
		r.renderListenQuestion(ctx, chatID, messageID, sess)
		return
	}

	if parts[1] != "ans" || len(parts) < 5 {
		raw, _ := json.Marshal(sess)
		_ = r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", []string{string(raw)})
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	qIdx, e1 := strconv.Atoi(parts[3])
	optIdx, e2 := strconv.Atoi(parts[4])
	if e1 != nil || e2 != nil || qIdx != sess.Index || qIdx >= len(sess.Items) {
		raw, _ := json.Marshal(sess)
		_ = r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", []string{string(raw)})
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Allaqachon javoblangan")
		return
	}

	item := sess.Items[qIdx]
	correct := optIdx == item.CorrectIndex
	if correct {
		sess.Score++
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "✅ To‘g‘ri!")
	} else {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "❌ Noto‘g‘ri")
	}
	sess.Index++
	raw, _ := json.Marshal(sess)
	_ = r.store.SaveWebQuizSession(ctx, user.TelegramID, "tg_listen", []string{string(raw)})

	var sb strings.Builder
	if correct {
		sb.WriteString("✅ <b>To‘g‘ri!</b>\n\n")
	} else {
		sb.WriteString("❌ <b>Noto‘g‘ri.</b>\n\n")
	}
	fmt.Fprintf(&sb, "🇷🇺 <b>%s</b>\n🇺🇿 <i>%s</i>", telegram.EscapeHTML(item.Stress), telegram.EscapeHTML(item.Uz))
	btn := "Keyingi audio ➡️"
	if sess.Index >= len(sess.Items) {
		btn = "Natijani ko‘rish 🏁"
	}
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: btn, CallbackData: "listen:next:" + sess.Nonce}}},
	})
}

func (r *Router) finishListeningQuiz(ctx context.Context, chatID, messageID int64, user db.User, sess listenSession) {
	now := time.Now()
	today, _ := r.store.CountQuizAttemptsToday(ctx, user.TelegramID, ListenAttemptType, now)
	xp := PracticeXP(sess.Score, today)
	if updated, err := r.store.RecordQuizAttempt(ctx, user.TelegramID, ListenAttemptType, sess.Score, len(sess.Items), xp, now); err == nil {
		user = updated
	}
	text := fmt.Sprintf("🏁 <b>Tinglash mashqi yakunlandi!</b>\n\n✅ Natija: <b>%d / %d</b>\n⭐ Qo‘shilgan XP: <b>+%d XP</b>\n🔥 Streak: <b>%d kun</b>",
		sess.Score, len(sess.Items), xp, user.CurrentStreak(now))
	if today >= MaxRewardedPracticeSessions {
		text += fmt.Sprintf("\n\n<i>XP tinglash mashqi uchun kuniga %d martagacha beriladi.</i>", MaxRewardedPracticeSessions)
	}
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{{Text: "🎧 Yana mashq", CallbackData: "listen:start"}},
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	})
}
