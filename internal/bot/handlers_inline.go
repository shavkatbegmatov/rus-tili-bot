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

func (r *Router) handleInlineQuery(ctx context.Context, iq *telegram.InlineQuery) {
	q := strings.ToLower(strings.TrimSpace(iq.Query))
	var matches []curriculum.VocabWord
	if q == "" {
		matches = r.catalog.VocabByLevel["A1"]
		if len(matches) > 10 {
			matches = matches[:10]
		}
	} else {
		for _, w := range r.catalog.AllVocab {
			if strings.Contains(strings.ToLower(w.Ru), q) ||
				strings.Contains(strings.ToLower(w.Uz), q) ||
				strings.Contains(strings.ToLower(w.Topic), q) {
				matches = append(matches, w)
				if len(matches) >= 15 {
					break
				}
			}
		}
	}

	results := make([]telegram.InlineQueryResultArticle, 0, len(matches))
	for _, w := range matches {
		msgText := fmt.Sprintf("🇷🇺 <b>%s</b> <i>[%s]</i>\n🇺🇿 %s\n\n💬 %s\n<i>%s</i>",
			telegram.EscapeHTML(w.Stress),
			telegram.EscapeHTML(w.Phonetic),
			telegram.EscapeHTML(w.Uz),
			telegram.EscapeHTML(w.ExampleRu),
			telegram.EscapeHTML(w.ExampleUz),
		)
		results = append(results, telegram.InlineQueryResultArticle{
			Type:        "article",
			ID:          w.ID,
			Title:       fmt.Sprintf("%s — %s", w.Stress, w.Uz),
			Description: fmt.Sprintf("%s · %s · %s", w.Level, w.Topic, w.Phonetic),
			InputMessageContent: telegram.InputTextMessageContent{
				MessageText: msgText,
				ParseMode:   "HTML",
			},
		})
	}
	if err := r.tg.AnswerInlineQuery(ctx, iq.ID, results, 120); err != nil {
		r.logger.Warn("answerInlineQuery failed", "err", err)
	}
}

func (r *Router) handleWordCommand(ctx context.Context, chatID int64, user db.User, query string) {
	word := strings.TrimSpace(query)
	if word == "" {
		_, _ = r.tg.SendMessage(ctx, chatID,
			"🔎 <b>So‘z tahlili va lug‘at</b>\n\nFoydalanish: <code>/word книга</code> yoki <code>/word идти</code>\n\nShuningdek istalgan chatda <code>@"+telegram.EscapeHTML(r.botUsername)+" salom</code> deb yozib lug‘atdan qidirishingiz mumkin.", nil)
		return
	}
	if utf8.RuneCountInString(word) > 60 {
		_, _ = r.tg.SendMessage(ctx, chatID, "Iltimos, qisqaroq so‘z kiriting (60 belgidan ko‘p emas).", nil)
		return
	}

	low := strings.ToLower(word)
	var sb strings.Builder
	for _, w := range r.catalog.AllVocab {
		if strings.ToLower(w.Ru) == low || strings.Contains(strings.ToLower(w.Uz), low) {
			fmt.Fprintf(&sb, "📚 <b>%s</b> <i>[%s]</i> (%s)\n🇺🇿 <b>%s</b>\n💬 %s\n<i>%s</i>\n\n",
				telegram.EscapeHTML(w.Stress), telegram.EscapeHTML(w.Phonetic), w.Level,
				telegram.EscapeHTML(w.Uz), telegram.EscapeHTML(w.ExampleRu), telegram.EscapeHTML(w.ExampleUz))
			break
		}
	}

	// Shared cache first (zero AI quota consumed).
	if cached, ok, err := r.store.GetWordAnalysis(ctx, low); err == nil && ok {
		sb.WriteString(telegram.FormatAITextHTML(cached))
		_, _ = r.tg.SendMessage(ctx, chatID, sb.String(), nil)
		return
	}

	if !r.gemini.IsEnabled() {
		if sb.Len() == 0 {
			sb.WriteString("Lug‘atda bu so‘z topilmadi. Chuqur tahlil uchun AI hozircha o‘chiq.")
		}
		_, _ = r.tg.SendMessage(ctx, chatID, sb.String(), nil)
		return
	}

	now := time.Now()
	allowed, _, err := r.store.CheckAndIncrementAIRateLimit(ctx, user.TelegramID, r.aiLimit, now)
	if err != nil {
		r.logger.Error("consume ai quota for word failed", "err", err)
		return
	}
	if !allowed {
		sb.WriteString("Bugungi AI limitingiz tugadi.")
		_, _ = r.tg.SendMessage(ctx, chatID, sb.String(), nil)
		return
	}

	_ = r.tg.SendChatAction(ctx, chatID, "typing")
	analysis, err := r.gemini.AnalyzeWord(ctx, word, user.Level)
	if err != nil {
		_ = r.store.RefundAIRequest(ctx, user.TelegramID, now)
		if sb.Len() == 0 {
			sb.WriteString("Tahlil yaratib bo‘lmadi: " + telegram.EscapeHTML(ai.FriendlyErrorUz(err)))
		}
		_, _ = r.tg.SendMessage(ctx, chatID, sb.String(), nil)
		return
	}
	_ = r.store.SaveWordAnalysis(ctx, low, analysis)
	sb.WriteString(telegram.FormatAITextHTML(analysis))
	_, _ = r.tg.SendMessage(ctx, chatID, sb.String(), nil)
}
