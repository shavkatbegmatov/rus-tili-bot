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
	CaseSessionSize  = 6 // questions in a one-case session
	CaseMixSize      = 8 // questions in a mixed or mistakes session
	CaseXPPerCorrect = 5
	// MaxRewardedCaseSessions caps how many case-trainer sessions per Tashkent day earn XP.
	MaxRewardedCaseSessions = 5
	// CaseAttemptType is the quiz_attempts.quiz_type of a finished case-trainer session.
	CaseAttemptType = "cases"

	CaseModeMix    = "mix"
	CaseModeReview = "review"
)

// caseSession is the drill set a learner is answering. Nonce ties buttons to this session, so
// buttons left on an older session's message cannot answer the current one.
type caseSession struct {
	Mode    string   `json:"mode"` // a case id, caseModeMix or caseModeReview
	Nonce   string   `json:"nonce"`
	ItemIDs []string `json:"item_ids"`
	Index   int      `json:"index"`
	Score   int      `json:"score"`
	Missed  []string `json:"missed,omitempty"`
}

var levelRank = map[string]int{"A1": 1, "A2": 2, "B1": 3, "B2": 4}

// CaseXP returns the XP for a finished case-trainer session: 5 per right answer while fewer than
// MaxRewardedCaseSessions sessions were already recorded today.
func CaseXP(score, sessionsToday int) int {
	if sessionsToday >= MaxRewardedCaseSessions {
		return 0
	}
	return score * CaseXPPerCorrect
}

// PickCaseDrills chooses up to n drills from pool. Drills at or below the learner's level come
// first, least often answered right first (random among equals); higher-level drills only fill
// a short set, lower levels first. The chosen drills are returned in random order.
func PickCaseDrills(pool []curriculum.CaseDrill, level string, stats map[string]db.CaseItemStat, n int, rng *rand.Rand) []string {
	rank, ok := levelRank[level]
	if !ok {
		rank = len(levelRank)
	}
	var fit, above []curriculum.CaseDrill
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

func (r *Router) caseSessionTitle(mode string) string {
	switch mode {
	case CaseModeMix:
		return "🔀 Aralash mashq"
	case CaseModeReview:
		return "🔁 Xatolar ustida ishlash"
	}
	if gc, ok := r.catalog.CaseByID[mode]; ok {
		return gc.Emoji + " " + gc.NameUz
	}
	return "🧩 Kelishik mashqi"
}

func caseMenuMarkup() *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: "🧩 Kelishiklar", CallbackData: "case:menu"}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
}

func (r *Router) sendCaseMenu(ctx context.Context, chatID, messageID int64, user db.User) {
	stats, err := r.store.CaseItemStats(ctx, user.TelegramID)
	if err != nil {
		r.logger.Warn("case stats failed", "err", err)
	}

	var sb strings.Builder
	sb.WriteString("🧩 <b>Kelishik trenajyori</b>\n\n" +
		"Rus tilida ot gapdagi vazifasiga qarab oltita shaklga — kelishikka kiradi. " +
		"Kelishikni tanlang: avval qisqa qoida, keyin 6 ta mashq. " +
		"«Aralash mashq» — barcha kelishiklardan 8 ta savol.\n\n")
	review := 0
	for _, gc := range r.catalog.Cases {
		right, total := 0, 0
		for _, d := range r.catalog.CaseDrillsByCase[gc.ID] {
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
		fmt.Fprintf(&sb, "%s <b>%s</b> — %s\n", gc.Emoji, telegram.EscapeHTML(gc.NameUz), progress)
	}
	if review > 0 {
		fmt.Fprintf(&sb, "\n🔁 Takrorlash kerak: <b>%d</b> ta xato", review)
	}

	var rows [][]telegram.InlineKeyboardButton
	var row []telegram.InlineKeyboardButton
	for _, gc := range r.catalog.Cases {
		row = append(row, telegram.InlineKeyboardButton{Text: gc.Emoji + " " + gc.ShortUz, CallbackData: "case:rule:" + gc.ID})
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🔀 Aralash mashq", CallbackData: "case:start:" + CaseModeMix}})
	if review > 0 {
		rows = append(rows, []telegram.InlineKeyboardButton{{Text: fmt.Sprintf("🔁 Xatolarim (%d)", review), CallbackData: "case:start:" + CaseModeReview}})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

// caseRuleText is the rule card shown before a case's drills.
func caseRuleText(gc curriculum.GrammarCase) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s <b>%s</b> — %s\n", gc.Emoji, telegram.EscapeHTML(gc.NameUz), telegram.EscapeHTML(gc.NameRu))
	fmt.Fprintf(&sb, "❓ Savollar: <b>%s</b>\n\n", telegram.EscapeHTML(gc.QuestionsRu))
	sb.WriteString(telegram.EscapeHTML(gc.SummaryUz) + "\n\n<b>Qachon ishlatiladi</b>\n")
	for _, u := range gc.UsesUz {
		sb.WriteString("• " + telegram.EscapeHTML(u) + "\n")
	}
	sb.WriteString("\n<b>Qo‘shimchalar</b>\n")
	for _, e := range gc.EndingsUz {
		sb.WriteString("• " + telegram.EscapeHTML(e) + "\n")
	}
	sb.WriteString("\n<b>Misollar</b>\n")
	for _, ex := range gc.Examples {
		fmt.Fprintf(&sb, "<b>%s</b>\n<i>%s</i>\n", telegram.EscapeHTML(ex.Stress), telegram.EscapeHTML(ex.Uz))
	}
	return sb.String()
}

func (r *Router) sendCaseRule(ctx context.Context, chatID, messageID int64, gc curriculum.GrammarCase) {
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: fmt.Sprintf("▶️ Mashqni boshlash (%d ta savol)", CaseSessionSize), CallbackData: "case:start:" + gc.ID}},
		{{Text: "⬅️ Kelishiklar", CallbackData: "case:menu"}, {Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
	r.editOrSend(ctx, chatID, messageID, caseRuleText(gc), markup)
}

// startCaseSession builds and saves a new session for mode and shows its first question. It
// returns a short notice for the button press, or "" when the session started.
func (r *Router) startCaseSession(ctx context.Context, chatID, messageID int64, user db.User, mode string) string {
	stats, err := r.store.CaseItemStats(ctx, user.TelegramID)
	if err != nil {
		r.logger.Warn("case stats failed", "err", err)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	var ids []string
	switch mode {
	case CaseModeMix:
		ids = PickCaseDrills(r.catalog.CaseDrills, user.Level, stats, CaseMixSize, rng)
	case CaseModeReview:
		due, err := r.store.CaseReviewItems(ctx, user.TelegramID, 100)
		if err != nil {
			r.logger.Warn("case review items failed", "err", err)
		}
		for _, id := range due {
			if _, ok := r.catalog.CaseDrillByID[id]; ok && len(ids) < CaseMixSize {
				ids = append(ids, id)
			}
		}
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		if len(ids) == 0 {
			r.sendCaseMenu(ctx, chatID, messageID, user)
			return "Takrorlash uchun xato qolmadi 👍"
		}
	default:
		if _, ok := r.catalog.CaseByID[mode]; !ok {
			r.sendCaseMenu(ctx, chatID, messageID, user)
			return ""
		}
		ids = PickCaseDrills(r.catalog.CaseDrillsByCase[mode], user.Level, stats, CaseSessionSize, rng)
	}
	if len(ids) == 0 {
		r.sendCaseMenu(ctx, chatID, messageID, user)
		return "Mashqlar topilmadi"
	}

	sess := caseSession{Mode: mode, Nonce: fmt.Sprintf("%06x", rng.Intn(1<<24)), ItemIDs: ids}
	raw, _ := json.Marshal(sess)
	if err := r.store.SaveCaseSession(ctx, user.TelegramID, string(raw)); err != nil {
		r.logger.Warn("save case session failed", "err", err)
		r.editOrSend(ctx, chatID, messageID, "Mashqni boshlashda xatolik yuz berdi. Birozdan so‘ng qayta urinib ko‘ring.", caseMenuMarkup())
		return ""
	}
	r.renderCaseQuestion(ctx, chatID, messageID, sess)
	return ""
}

func (r *Router) renderCaseQuestion(ctx context.Context, chatID, messageID int64, sess caseSession) {
	d, ok := r.catalog.CaseDrillByID[sess.ItemIDs[sess.Index]]
	if !ok {
		r.editOrSend(ctx, chatID, messageID, "Savol topilmadi.", caseMenuMarkup())
		return
	}
	sentence := strings.Replace(telegram.EscapeHTML(d.SentenceRu), curriculum.CaseDrillGap, "<b>____</b>", 1)
	text := fmt.Sprintf("<b>%s</b> · %d / %d\n\n%s\n🔤 So‘z: <b>%s</b>\n🇺🇿 <i>%s</i>\n\nTo‘g‘ri shaklni tanlang 👇",
		telegram.EscapeHTML(r.caseSessionTitle(sess.Mode)), sess.Index+1, len(sess.ItemIDs),
		sentence, telegram.EscapeHTML(d.Base), telegram.EscapeHTML(d.Uz))

	var rows [][]telegram.InlineKeyboardButton
	var row []telegram.InlineKeyboardButton
	for i, opt := range d.Options {
		row = append(row, telegram.InlineKeyboardButton{
			Text:         opt,
			CallbackData: fmt.Sprintf("case:ans:%s:%d:%d", sess.Nonce, sess.Index, i),
		})
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "❌ To‘xtatish", CallbackData: "case:menu"}})
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleCaseCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) < 2 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	switch parts[1] {
	case "menu":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		r.sendCaseMenu(ctx, chatID, messageID, user)
		return
	case "rule":
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if len(parts) >= 3 {
			if gc, ok := r.catalog.CaseByID[parts[2]]; ok {
				r.sendCaseRule(ctx, chatID, messageID, gc)
				return
			}
		}
		r.sendCaseMenu(ctx, chatID, messageID, user)
		return
	case "start":
		mode := ""
		if len(parts) >= 3 {
			mode = parts[2]
		}
		notice := r.startCaseSession(ctx, chatID, messageID, user, mode)
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, notice)
		return
	case "ans", "next":
	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}

	raw, err := r.store.GetCaseSession(ctx, user.TelegramID)
	var sess caseSession
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &sess)
	}
	if err != nil || raw == "" || len(parts) < 3 || parts[2] != sess.Nonce {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu mashq yakunlangan")
		r.sendCaseMenu(ctx, chatID, messageID, user)
		return
	}

	if parts[1] == "next" {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		if sess.Index >= len(sess.ItemIDs) {
			r.finishCaseSession(ctx, chatID, messageID, user, sess, raw)
			return
		}
		r.renderCaseQuestion(ctx, chatID, messageID, sess)
		return
	}

	// case:ans:<nonce>:<question index>:<option index>
	if len(parts) < 5 {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
		return
	}
	qIdx, err1 := strconv.Atoi(parts[3])
	optIdx, err2 := strconv.Atoi(parts[4])
	if err1 != nil || err2 != nil || qIdx != sess.Index || qIdx >= len(sess.ItemIDs) {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
		return
	}
	d, ok := r.catalog.CaseDrillByID[sess.ItemIDs[qIdx]]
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
	swapped, err := r.store.AnswerCaseItem(ctx, user.TelegramID, raw, string(updated), d.ID, correct, time.Now())
	if err != nil || !swapped {
		if err != nil {
			r.logger.Warn("record case answer failed", "err", err)
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Bu savol allaqachon javoblangan")
		return
	}
	if correct {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "✅ To‘g‘ri!")
	} else {
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "❌ Noto‘g‘ri")
	}

	var sb strings.Builder
	if correct {
		sb.WriteString("✅ <b>To‘g‘ri!</b>\n\n")
	} else {
		fmt.Fprintf(&sb, "❌ <b>Noto‘g‘ri.</b> Siz tanlagan shakl: <s>%s</s>\n\n", telegram.EscapeHTML(d.Options[optIdx]))
	}
	sb.WriteString(caseFilledHTML(d) + "\n")
	sb.WriteString("🇺🇿 <i>" + telegram.EscapeHTML(d.Uz) + "</i>\n\n")
	if gc, ok := r.catalog.CaseByID[d.Case]; ok {
		fmt.Fprintf(&sb, "💡 <b>%s</b> (%s): ", telegram.EscapeHTML(gc.NameUz), telegram.EscapeHTML(gc.QuestionsRu))
	} else {
		sb.WriteString("💡 ")
	}
	sb.WriteString(telegram.EscapeHTML(d.ExplanationUz))

	btn := "Keyingi savol ➡️"
	if sess.Index >= len(sess.ItemIDs) {
		btn = "Natijani ko‘rish 🏁"
	}
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: btn, CallbackData: "case:next:" + sess.Nonce}},
	}}
	r.editOrSend(ctx, chatID, messageID, sb.String(), markup)
}

// caseFilledHTML is the drill's sentence with the right form in bold.
func caseFilledHTML(d curriculum.CaseDrill) string {
	return strings.Replace(telegram.EscapeHTML(d.SentenceRu), curriculum.CaseDrillGap, "<b>"+telegram.EscapeHTML(d.Answer())+"</b>", 1)
}

func (r *Router) finishCaseSession(ctx context.Context, chatID, messageID int64, user db.User, sess caseSession, raw string) {
	// Only the press that actually removes the session may record and reward it.
	if deleted, err := r.store.DeleteCaseSession(ctx, user.TelegramID, raw); err != nil || !deleted {
		return
	}
	total := len(sess.ItemIDs)
	now := time.Now()
	today, err := r.store.CountQuizAttemptsToday(ctx, user.TelegramID, CaseAttemptType, now)
	if err != nil {
		r.logger.Warn("count case sessions failed", "err", err)
		today = MaxRewardedCaseSessions // pay nothing rather than too much
	}
	xp := CaseXP(sess.Score, today)
	if updated, err := r.store.RecordQuizAttempt(ctx, user.TelegramID, CaseAttemptType, sess.Score, total, xp, now); err != nil {
		r.logger.Warn("record case session failed", "err", err)
		xp = 0
	} else {
		user = updated
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "🏁 <b>Mashq yakunlandi!</b>\n%s\n\n✅ Natija: <b>%d / %d</b>\n⭐ Qo‘shilgan XP: <b>+%d XP</b>\n🔥 Streak: <b>%d kun</b>",
		telegram.EscapeHTML(r.caseSessionTitle(sess.Mode)), sess.Score, total, xp, user.StreakDays)
	if len(sess.Missed) > 0 {
		sb.WriteString("\n\n❗ <b>To‘g‘ri shakllarni yana bir bor ko‘ring:</b>\n")
		for _, id := range sess.Missed {
			if d, ok := r.catalog.CaseDrillByID[id]; ok {
				sb.WriteString("• " + caseFilledHTML(d) + "\n")
			}
		}
		if len(sess.Missed) == 1 {
			sb.WriteString("\n🔁 Bu gap «Xatolarim» bo‘limiga qo‘shildi va keyinroq yana so‘raladi.")
		} else {
			sb.WriteString("\n🔁 Bu gaplar «Xatolarim» bo‘limiga qo‘shildi va keyinroq yana so‘raladi.")
		}
	} else if sess.Mode == CaseModeReview {
		sb.WriteString("\n\n🎉 Barcha xatolar tuzatildi!")
	} else {
		sb.WriteString("\n\n🎉 Hammasi to‘g‘ri, zo‘r!")
	}
	if today >= MaxRewardedCaseSessions {
		fmt.Fprintf(&sb, "\n\n<i>XP kelishik mashqi uchun kuniga %d martagacha beriladi.</i>", MaxRewardedCaseSessions)
	}

	again := "🔄 Yana mashq"
	if sess.Mode == CaseModeReview {
		again = "🔁 Xatolarim"
	}
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{{Text: again, CallbackData: "case:start:" + sess.Mode}, {Text: "🧩 Kelishiklar", CallbackData: "case:menu"}},
		{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
	r.editOrSend(ctx, chatID, messageID, sb.String(), markup)
}
