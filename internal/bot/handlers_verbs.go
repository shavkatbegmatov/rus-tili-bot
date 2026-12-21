package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const (
	VerbSessionSize         = 6
	VerbMixSize             = 8
	VerbXPPerCorrect        = 5
	MaxRewardedVerbSessions = 5
	VerbAttemptType         = "verbs"

	VerbModeMix    = "mix"
	VerbModeReview = "review"
)

// VerbXP returns XP for a finished verb-trainer session under the daily session cap.
func VerbXP(score, sessionsToday int) int {
	if sessionsToday >= MaxRewardedVerbSessions {
		return 0
	}
	return score * VerbXPPerCorrect
}

// PickVerbDrills picks up to n drills prioritizing the learner's level and least-correct items.
func PickVerbDrills(pool []curriculum.VerbDrill, level string, stats map[string]db.CaseItemStat, n int, rng *rand.Rand) []string {
	rank, ok := levelRank[level]
	if !ok {
		rank = len(levelRank)
	}
	var fit, above []curriculum.VerbDrill
	for _, d := range pool {
		if levelRank[d.Level] <= rank {
			fit = append(fit, d)
		} else {
			above = append(above, d)
		}
	}
	rng.Shuffle(len(fit), func(i, j int) { fit[i], fit[j] = fit[j], fit[i] })
	sort.SliceStable(fit, func(i, j int) bool { return stats[fit[i].ID].Correct < stats[fit[j].ID].Correct })
	rng.Shuffle(len(above), func(i, j int) { above[i], above[j] = above[j], above[i] })
	sort.SliceStable(above, func(i, j int) bool {
		a, b := above[i], above[j]
		if levelRank[a.Level] != levelRank[b.Level] {
			return levelRank[a.Level] < levelRank[b.Level]
		}
		return stats[a.ID].Correct < stats[b.ID].Correct
	})
	ids := make([]string, 0, n)
	for _, d := range append(fit, above...) {
		if len(ids) == n {
			break
		}
		ids = append(ids, d.ID)
	}
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	return ids
}

type verbSession struct {
	Mode    string   `json:"mode"`
	Nonce   string   `json:"nonce"`
	ItemIDs []string `json:"item_ids"`
	Index   int      `json:"index"`
	Score   int      `json:"score"`
	Missed  []string `json:"missed,omitempty"`
}

func (r *Router) verbSessionTitle(mode string) string {
	switch mode {
	case VerbModeMix:
		return "🔀 Aralash fe’llar"
	case VerbModeReview:
		return "🔁 Xatolar ustida ishlash"
	}
	if vt, ok := r.catalog.VerbByID[mode]; ok {
		return vt.Emoji + " " + vt.NameUz
	}
	return "📖 Fe’l mashqi"
}

func verbMenuMarkup() *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: "📖 Fe’llar", CallbackData: "verb:menu"}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
}

func (r *Router) sendVerbMenu(ctx context.Context, chatID, messageID int64, user db.User) {
	stats, _ := r.store.VerbItemStats(ctx, user.TelegramID)
	var sb strings.Builder
	sb.WriteString("📖 <b>Fe’l trenajyori</b>\n\n" +
		"Tuslanish, noto‘g‘ri fe’llar, НСВ/СВ va harakat fe’llarini qisqa qoida hamda mashqlar bilan o‘rganing.\n\n")
	review := 0
	for _, vt := range r.catalog.Verbs {
		right, total := 0, 0
		for _, d := range r.catalog.VerbDrillsByTopic[vt.ID] {
			st := stats[d.ID]
			right += st.Correct
			total += st.Correct + st.Wrong
			if st.NeedsReview {
				review++
			}
		}
		progress := "hali mashq qilinmagan"
		if total > 0 {
			progress = fmt.Sprintf("%d%% to‘g‘ri (%d / %d)", right*100/total, right, total)
		}
		fmt.Fprintf(&sb, "%s <b>%s</b> — %s\n", vt.Emoji, telegram.EscapeHTML(vt.NameUz), progress)
	}
	if review > 0 {
		fmt.Fprintf(&sb, "\n🔁 Takrorlash kerak: <b>%d</b> ta xato", review)
	}

	var rows [][]telegram.InlineKeyboardButton
	var row []telegram.InlineKeyboardButton
	for _, vt := range r.catalog.Verbs {
		row = append(row, telegram.InlineKeyboardButton{Text: vt.Emoji + " " + vt.ShortUz, CallbackData: "verb:rule:" + vt.ID})
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🔀 Aralash mashq", CallbackData: "verb:start:" + VerbModeMix}})
	if review > 0 {
		rows = append(rows, []telegram.InlineKeyboardButton{{Text: fmt.Sprintf("🔁 Xatolarim (%d)", review), CallbackData: "verb:start:" + VerbModeReview}})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) sendVerbRule(ctx context.Context, chatID, messageID int64, vt curriculum.VerbTopic) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s <b>%s</b> — %s\n\n%s\n\n<b>Qachon ishlatiladi</b>\n",
		vt.Emoji, telegram.EscapeHTML(vt.NameUz), telegram.EscapeHTML(vt.NameRu), telegram.EscapeHTML(vt.SummaryUz))
	for _, u := range vt.UsesUz {
		sb.WriteString("• " + telegram.EscapeHTML(u) + "\n")
	}
	sb.WriteString("\n<b>Asosiy shakllar</b>\n")
	for _, p := range vt.PatternsUz {
		sb.WriteString("• " + telegram.EscapeHTML(p) + "\n")
	}
	sb.WriteString("\n<b>Misollar</b>\n")
	for _, ex := range vt.Examples {
		fmt.Fprintf(&sb, "<b>%s</b>\n<i>%s</i>\n", telegram.EscapeHTML(ex.Stress), telegram.EscapeHTML(ex.Uz))
	}
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: fmt.Sprintf("▶️ Mashqni boshlash (%d ta savol)", VerbSessionSize), CallbackData: "verb:start:" + vt.ID}},
		{{Text: "⬅️ Fe’llar", CallbackData: "verb:menu"}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
	r.editOrSend(ctx, chatID, messageID, sb.String(), markup)
}

func (r *Router) startVerbSession(ctx context.Context, chatID, messageID int64, user db.User, mode string) string {
	stats, _ := r.store.VerbItemStats(ctx, user.TelegramID)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	var ids []string
	switch mode {
	case VerbModeMix:
		ids = PickVerbDrills(r.catalog.VerbDrills, user.Level, stats, VerbMixSize, rng)
	case VerbModeReview:
		due, _ := r.store.VerbReviewItems(ctx, user.TelegramID, 100)
		for _, id := range due {
			if _, ok := r.catalog.VerbDrillByID[id]; ok && len(ids) < VerbMixSize {
				ids = append(ids, id)
			}
		}
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		if len(ids) == 0 {
			r.sendVerbMenu(ctx, chatID, messageID, user)
			return "Takrorlash uchun xato qolmadi 👍"
		}
	default:
		if _, ok := r.catalog.VerbByID[mode]; !ok {
			r.sendVerbMenu(ctx, chatID, messageID, user)
			return ""
		}
		ids = PickVerbDrills(r.catalog.VerbDrillsByTopic[mode], user.Level, stats, VerbSessionSize, rng)
	}
	if len(ids) == 0 {
		r.sendVerbMenu(ctx, chatID, messageID, user)
		return "Mashqlar topilmadi"
	}
	sess := verbSession{Mode: mode, Nonce: fmt.Sprintf("%06x", rng.Intn(1<<24)), ItemIDs: ids}
	raw, _ := json.Marshal(sess)
	if err := r.store.SaveVerbSession(ctx, user.TelegramID, string(raw)); err != nil {
		r.editOrSend(ctx, chatID, messageID, "Mashqni boshlashda xatolik.", verbMenuMarkup())
		return ""
	}
	r.renderVerbQuestion(ctx, chatID, messageID, sess)
	return ""
}

func (r *Router) renderVerbQuestion(ctx context.Context, chatID, messageID int64, sess verbSession) {
	d, ok := r.catalog.VerbDrillByID[sess.ItemIDs[sess.Index]]
	if !ok {
		r.editOrSend(ctx, chatID, messageID, "Savol topilmadi.", verbMenuMarkup())
		return
	}
	sentence := strings.Replace(telegram.EscapeHTML(d.SentenceRu), curriculum.CaseDrillGap, "<b>____</b>", 1)
	text := fmt.Sprintf("<b>%s</b> · %d / %d\n\n%s\n🔤 Fe’l: <b>%s</b>\n🇺🇿 <i>%s</i>\n\nTo‘g‘ri shaklni tanlang 👇",
		telegram.EscapeHTML(r.verbSessionTitle(sess.Mode)), sess.Index+1, len(sess.ItemIDs),
		sentence, telegram.EscapeHTML(d.Base), telegram.EscapeHTML(d.Uz))
	var rows [][]telegram.InlineKeyboardButton
	var row []telegram.InlineKeyboardButton
	for i, opt := range d.Options {
		row = append(row, telegram.InlineKeyboardButton{
			Text:         opt,
			CallbackData: fmt.Sprintf("verb:ans:%s:%d:%d", sess.Nonce, sess.Index, i),
		})
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "❌ To‘xtatish", CallbackData: "verb:menu"}})
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleVerbCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "menu":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.sendVerbMenu(ctx, chatID, messageID, user)
		return
	case "rule":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) >= 3 {
			if vt, ok := r.catalog.VerbByID[parts[2]]; ok {
				r.sendVerbRule(ctx, chatID, messageID, vt)
				return
			}
		}
		r.sendVerbMenu(ctx, chatID, messageID, user)
		return
	case "start":
		mode := ""
		if len(parts) >= 3 {
			mode = parts[2]
		}
		notice := r.startVerbSession(ctx, chatID, messageID, user, mode)
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, notice)
		return
	case "ans", "next":
	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}

	raw, err := r.store.GetVerbSession(ctx, user.TelegramID)
	var sess verbSession
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &sess)
	}
	if err != nil || raw == "" || len(parts) < 3 || parts[2] != sess.Nonce {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu mashq yakunlangan")
		r.sendVerbMenu(ctx, chatID, messageID, user)
		return
	}
	if parts[1] == "next" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if sess.Index >= len(sess.ItemIDs) {
			r.finishVerbSession(ctx, chatID, messageID, user, sess, raw)
			return
		}
		r.renderVerbQuestion(ctx, chatID, messageID, sess)
		return
	}
	if len(parts) < 5 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	qIdx, e1 := strconv.Atoi(parts[3])
	optIdx, e2 := strconv.Atoi(parts[4])
	if e1 != nil || e2 != nil || qIdx != sess.Index || qIdx >= len(sess.ItemIDs) {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
		return
	}
	d, ok := r.catalog.VerbDrillByID[sess.ItemIDs[qIdx]]
	if !ok || optIdx < 0 || optIdx >= len(d.Options) {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Savol topilmadi")
		return
	}
	correct := optIdx == d.CorrectIndex
	if correct {
		sess.Score++
	} else {
		sess.Missed = append(sess.Missed, d.ID)
	}
	sess.Index++
	updated, _ := json.Marshal(sess)
	swapped, err := r.store.AnswerVerbItem(ctx, user.TelegramID, raw, string(updated), d.ID, correct, time.Now())
	if err != nil || !swapped {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
		return
	}
	if correct {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "✅ To‘g‘ri!")
	} else {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "❌ Noto‘g‘ri")
	}
	filled := strings.Replace(telegram.EscapeHTML(d.SentenceRu), curriculum.CaseDrillGap, "<b>"+telegram.EscapeHTML(d.Answer())+"</b>", 1)
	var sb strings.Builder
	if correct {
		sb.WriteString("✅ <b>To‘g‘ri!</b>\n\n")
	} else {
		fmt.Fprintf(&sb, "❌ <b>Noto‘g‘ri.</b> Siz tanlagan: <s>%s</s>\n\n", telegram.EscapeHTML(d.Options[optIdx]))
	}
	fmt.Fprintf(&sb, "%s\n🇺🇿 <i>%s</i>\n\n💡 %s", filled, telegram.EscapeHTML(d.Uz), telegram.EscapeHTML(d.ExplanationUz))
	btn := "Keyingi savol ➡️"
	if sess.Index >= len(sess.ItemIDs) {
		btn = "Natijani ko‘rish 🏁"
	}
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: btn, CallbackData: "verb:next:" + sess.Nonce}}},
	})
}

func (r *Router) finishVerbSession(ctx context.Context, chatID, messageID int64, user db.User, sess verbSession, raw string) {
	if deleted, err := r.store.DeleteVerbSession(ctx, user.TelegramID, raw); err != nil || !deleted {
		return
	}
	now := time.Now()
	today, err := r.store.CountQuizAttemptsToday(ctx, user.TelegramID, VerbAttemptType, now)
	if err != nil {
		today = MaxRewardedVerbSessions
	}
	xp := VerbXP(sess.Score, today)
	if updated, err := r.store.RecordQuizAttempt(ctx, user.TelegramID, VerbAttemptType, sess.Score, len(sess.ItemIDs), xp, now); err == nil {
		user = updated
	}
	text := fmt.Sprintf("🏁 <b>Mashq yakunlandi!</b>\n%s\n\n✅ Natija: <b>%d / %d</b>\n⭐ Qo‘shilgan XP: <b>+%d XP</b>\n🔥 Streak: <b>%d kun</b>",
		telegram.EscapeHTML(r.verbSessionTitle(sess.Mode)), sess.Score, len(sess.ItemIDs), xp, user.CurrentStreak(now))
	if today >= MaxRewardedVerbSessions {
		text += fmt.Sprintf("\n\n<i>XP fe’l mashqi uchun kuniga %d martagacha beriladi.</i>", MaxRewardedVerbSessions)
	}
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{
			{{Text: "🔄 Yana mashq", CallbackData: "verb:start:" + sess.Mode}, {Text: "📖 Fe’llar", CallbackData: "verb:menu"}},
			{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
		},
	})
}
