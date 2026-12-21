package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/srs"
	"rus_tili_bot/internal/telegram"
)

func (r *Router) resolveWord(ctx context.Context, telegramID int64, wordID string) (curriculum.VocabWord, bool) {
	if w, ok := r.catalog.VocabByID[wordID]; ok {
		return w, true
	}
	if strings.HasPrefix(wordID, "cw_") {
		cw, err := r.store.GetCustomWord(ctx, telegramID, wordID)
		if err == nil {
			return curriculum.VocabWord{
				ID:        cw.WordID,
				Level:     "Shaxsiy",
				Topic:     "Mening so‘zlarim",
				Ru:        cw.Ru,
				Stress:    cw.Ru,
				Phonetic:  "shaxsiy",
				Uz:        cw.Uz,
				POS:       "so‘z",
				ExampleRu: cw.ExampleRu,
				ExampleUz: cw.ExampleUz,
			}, true
		}
	}
	return curriculum.VocabWord{}, false
}

func (r *Router) sendSRSCard(ctx context.Context, chatID, messageID int64, user db.User, reveal bool) {
	now := time.Now()
	due, err := r.store.GetDueCards(ctx, user.TelegramID, now, 1)
	if err != nil {
		r.editOrSend(ctx, chatID, messageID, "Kartochkalarni yuklashda xatolik.", r.backHomeMarkup())
		return
	}
	if len(due) == 0 {
		added, _ := r.store.EnrollWords(ctx, user.TelegramID, r.catalog.VocabIDsForLevel(user.Level), 10, now)
		if added > 0 {
			due, _ = r.store.GetDueCards(ctx, user.TelegramID, now, 1)
		}
	}

	stats, _ := r.store.GetSRSStats(ctx, user.TelegramID, now)
	if len(due) == 0 {
		text := fmt.Sprintf(
			"🎉 <b>Ajoyib! Bugungi barcha so‘zlar takrorlandi.</b>\n\n"+
				"📚 Jami so‘zlaringiz: <b>%d</b>\n"+
				"🧠 Yodlangan (21+ kun): <b>%d</b>\n"+
				"🔥 Bugun takrorlandi: <b>%d</b>",
			stats.TotalEnrolled, stats.Mastered, stats.ReviewedToday,
		)
		markup := &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{
				{{Text: "➕ Yana 10 ta yangi so‘z qo‘shish", CallbackData: "srs:enroll"}},
				{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
			},
		}
		r.editOrSend(ctx, chatID, messageID, text, markup)
		return
	}

	card := due[0]
	word, ok := r.resolveWord(ctx, user.TelegramID, card.WordID)
	if !ok {
		r.editOrSend(ctx, chatID, messageID, "So‘z topilmadi.", r.backHomeMarkup())
		return
	}

	r.renderFlashcard(ctx, chatID, messageID, card, word, stats, reveal, now)
}

func (r *Router) renderFlashcard(ctx context.Context, chatID, messageID int64, card db.SRSCardRecord, word curriculum.VocabWord, stats db.SRSStats, reveal bool, now time.Time) {
	if !reveal {
		text := fmt.Sprintf(
			"🃏 <b>So‘z kartochkasi (%s · %s)</b>\n"+
				"Navbatda: <b>%d</b> | Bugun: <b>%d</b>\n\n"+
				"🇷🇺 <b>%s</b>\n"+
				"🗣 <i>[%s]</i> · %s\n\n"+
				"Tarjimasini eslab ko‘ring va pastdagi tugmani bosing:",
			telegram.EscapeHTML(word.Level),
			telegram.EscapeHTML(word.Topic),
			stats.DueNow,
			stats.ReviewedToday,
			telegram.EscapeHTML(word.Stress),
			telegram.EscapeHTML(word.Phonetic),
			telegram.EscapeHTML(word.POS),
		)
		markup := &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{
				{{Text: "👁 Tarjimasini ko‘rish", CallbackData: "srs:show:" + word.ID}},
				{
					{Text: "🔊 Tinglash", CallbackData: "srs:audio:" + word.ID},
					{Text: "🏠 Bosh menyu", CallbackData: "menu:home"},
				},
			},
		}
		r.editOrSend(ctx, chatID, messageID, text, markup)
		return
	}

	state := srs.CardState{
		Repetitions:  card.Repetitions,
		IntervalDays: card.IntervalDays,
		EaseFactor:   card.EaseFactor,
		Lapses:       card.Lapses,
		NextReviewAt: card.NextReviewAt,
	}

	text := fmt.Sprintf(
		"🃏 <b>%s</b> — <b>%s</b>\n"+
			"🗣 <i>[%s]</i> · %s\n\n"+
			"💬 <b>Misol:</b>\n"+
			"🇷🇺 %s\n"+
			"🇺🇿 <i>%s</i>\n\n"+
			"Bu so‘zni qanchalik yaxshi esladingiz?",
		telegram.EscapeHTML(word.Stress),
		telegram.EscapeHTML(word.Uz),
		telegram.EscapeHTML(word.Phonetic),
		telegram.EscapeHTML(word.POS),
		telegram.EscapeHTML(word.ExampleRu),
		telegram.EscapeHTML(word.ExampleUz),
	)

	markup := &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{
				{Text: "❌ Qayta (" + srs.FormatIntervalUz(srs.RatingAgain, state, now) + ")", CallbackData: fmt.Sprintf("srs:rate:%s:%d", word.ID, srs.RatingAgain)},
				{Text: "😅 Qiyin (" + srs.FormatIntervalUz(srs.RatingHard, state, now) + ")", CallbackData: fmt.Sprintf("srs:rate:%s:%d", word.ID, srs.RatingHard)},
			},
			{
				{Text: "✅ Yaxshi (" + srs.FormatIntervalUz(srs.RatingGood, state, now) + ")", CallbackData: fmt.Sprintf("srs:rate:%s:%d", word.ID, srs.RatingGood)},
				{Text: "⚡ Oson (" + srs.FormatIntervalUz(srs.RatingEasy, state, now) + ")", CallbackData: fmt.Sprintf("srs:rate:%s:%d", word.ID, srs.RatingEasy)},
			},
			{
				{Text: "🔊 Tinglash", CallbackData: "srs:audio:" + word.ID},
				{Text: "🏠 Bosh menyu", CallbackData: "menu:home"},
			},
		},
	}
	r.editOrSend(ctx, chatID, messageID, text, markup)
}

func (r *Router) handleSRSCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	now := time.Now()
	switch parts[1] {
	case "enroll":
		added, err := r.store.EnrollWords(ctx, user.TelegramID, r.catalog.VocabIDsForLevel(user.Level), 10, now)
		if err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
			return
		}
		if added == 0 {
			// Fallback to all levels if current level words are all enrolled.
			added, _ = r.store.EnrollWords(ctx, user.TelegramID, r.catalog.VocabIDsForLevel("ALL"), 10, now)
		}
		if added == 0 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Barcha so‘zlar allaqachon qo‘shilgan!")
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, fmt.Sprintf("+%d ta yangi so‘z qo‘shildi!", added))
		r.sendSRSCard(ctx, chatID, messageID, user, false)

	case "show":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) < 3 {
			return
		}
		wordID := parts[2]
		word, ok := r.resolveWord(ctx, user.TelegramID, wordID)
		if !ok {
			return
		}
		card, err := r.store.GetSRSCard(ctx, user.TelegramID, wordID)
		if err != nil {
			r.sendSRSCard(ctx, chatID, messageID, user, true)
			return
		}
		stats, _ := r.store.GetSRSStats(ctx, user.TelegramID, now)
		r.renderFlashcard(ctx, chatID, messageID, card, word, stats, true, now)

	case "rate":
		if len(parts) < 4 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		wordID := parts[2]
		rating, err := strconv.Atoi(parts[3])
		if err != nil || rating < 1 || rating > 4 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		card, err := r.store.GetSRSCard(ctx, user.TelegramID, wordID)
		if err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Kartochka topilmadi")
			return
		}
		next := srs.Review(srs.CardState{
			Repetitions:  card.Repetitions,
			IntervalDays: card.IntervalDays,
			EaseFactor:   card.EaseFactor,
			Lapses:       card.Lapses,
			NextReviewAt: card.NextReviewAt,
		}, rating, now)

		card.Repetitions = next.Repetitions
		card.IntervalDays = next.IntervalDays
		card.EaseFactor = next.EaseFactor
		card.Lapses = next.Lapses
		card.NextReviewAt = next.NextReviewAt

		updatedUser, xpAwarded, err := r.store.SaveSRSCard(ctx, card, srs.ReviewXP, now)
		if errors.Is(err, db.ErrCardNotDue) {
			// Old message button or double tap: the card was already reviewed.
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu so‘z allaqachon takrorlangan")
			r.sendSRSCard(ctx, chatID, messageID, user, false)
			return
		}
		if err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Saqlashda xatolik")
			return
		}
		if xpAwarded > 0 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, fmt.Sprintf("+%d XP ⭐", xpAwarded))
		} else {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, srs.NoReviewXPNoteUz)
		}
		r.sendSRSCard(ctx, chatID, messageID, updatedUser, false)

	case "audio":
		if len(parts) < 3 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		if !r.tts.IsEnabled() {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Audio uchun GEMINI_API_KEY kiritilmagan")
			return
		}
		word, ok := r.resolveWord(ctx, user.TelegramID, parts[2])
		if !ok {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "So‘z topilmadi")
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Talaffuz yuklanmoqda...")
		_ = r.tg.SendChatAction(ctx, chatID, "upload_voice")

		wav, err := r.tts.GetOrSynthesize(ctx, word.Ru)
		if err != nil {
			r.logger.Warn("srs tts failed", "word_id", word.ID, "err", err)
			_, _ = r.tg.SendMessage(ctx, chatID, "Audio yaratishda xatolik: "+telegram.EscapeHTML(ai.FriendlyErrorUz(err)), nil)
			return
		}
		caption := fmt.Sprintf("🔊 <b>%s</b> [%s]\n🇺🇿 %s",
			telegram.EscapeHTML(word.Stress), telegram.EscapeHTML(word.Phonetic), telegram.EscapeHTML(word.Uz))
		_ = r.tg.SendAudio(ctx, chatID, word.ID+".wav", wav, word.Ru, caption)
	}
}
