package bot

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

func (f *guardFixture) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.texts = nil
}

func loadCaseSession(t *testing.T, f *guardFixture) (caseSession, string) {
	t.Helper()
	raw, err := f.store.GetCaseSession(t.Context(), f.user.ID)
	if err != nil {
		t.Fatalf("get case session: %v", err)
	}
	var s caseSession
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatalf("decode case session: %v", err)
		}
	}
	return s, raw
}

// answerCaseSession answers every remaining question (right when right(i) is true) and presses
// the final "Natija" button.
func answerCaseSession(t *testing.T, f *guardFixture, right func(i int) bool) caseSession {
	t.Helper()
	sess, _ := loadCaseSession(t, f)
	for sess.Index < len(sess.ItemIDs) {
		d := f.router.catalog.CaseDrillByID[sess.ItemIDs[sess.Index]]
		opt := d.CorrectIndex
		if !right(sess.Index) {
			opt = (d.CorrectIndex + 1) % len(d.Options)
		}
		f.callback(t, fmt.Sprintf("case:ans:%s:%d:%d", sess.Nonce, sess.Index, opt))
		next, _ := loadCaseSession(t, f)
		if next.Index != sess.Index+1 {
			t.Fatalf("answer %d not recorded: index %d", sess.Index, next.Index)
		}
		sess = next
		f.callback(t, "case:next:"+sess.Nonce)
	}
	return sess
}

func userXP(t *testing.T, f *guardFixture) int {
	t.Helper()
	u, err := f.store.GetUser(t.Context(), f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return u.XP
}

func TestCaseTrainerFlow(t *testing.T) {
	f := newGuardFixture(t)
	ctx := t.Context()
	cat := f.router.catalog

	f.command(t, "/cases")
	if out := f.sent(); !strings.Contains(out, "Kelishik trenajyori") || !strings.Contains(out, "hali mashq qilinmagan") {
		t.Fatalf("case menu not shown:\n%s", out)
	}

	f.reset()
	f.callback(t, "case:rule:prep")
	if out := f.sent(); !strings.Contains(out, "O‘rin-payt kelishigi") || !strings.Contains(out, "Предложный падеж") {
		t.Fatalf("rule card not shown:\n%s", out)
	}

	// An A1 learner gets the A1 drills of the case first, topped up from A2.
	f.callback(t, "case:start:prep")
	sess, raw := loadCaseSession(t, f)
	if sess.Mode != "prep" || len(sess.ItemIDs) != CaseSessionSize || sess.Nonce == "" {
		t.Fatalf("unexpected session: %+v", sess)
	}
	levels := map[string]int{}
	for _, id := range sess.ItemIDs {
		d := cat.CaseDrillByID[id]
		if d.Case != "prep" {
			t.Fatalf("drill %s is not prepositional", id)
		}
		levels[d.Level]++
	}
	if levels["A1"] != 5 || levels["A2"] != 1 {
		t.Fatalf("A1 learner got levels %v", levels)
	}

	// Buttons from another session do nothing.
	f.reset()
	f.callback(t, "case:ans:zzzzzz:0:0")
	if _, now := loadCaseSession(t, f); now != raw {
		t.Fatal("a stale button changed the session")
	}
	if !strings.Contains(f.sent(), "Bu mashq yakunlangan") {
		t.Fatalf("stale button not explained:\n%s", f.sent())
	}

	// A second tap on an answered question counts once.
	first := cat.CaseDrillByID[sess.ItemIDs[0]]
	f.callback(t, fmt.Sprintf("case:ans:%s:0:%d", sess.Nonce, first.CorrectIndex))
	f.callback(t, fmt.Sprintf("case:ans:%s:0:%d", sess.Nonce, (first.CorrectIndex+1)%4))
	if s, _ := loadCaseSession(t, f); s.Index != 1 || s.Score != 1 {
		t.Fatalf("double tap counted twice: %+v", s)
	}
	f.callback(t, "case:next:"+sess.Nonce)

	// Answers 0, 2, 4 right and 1, 3, 5 wrong.
	f.reset()
	done := answerCaseSession(t, f, func(i int) bool { return i%2 == 0 })
	if done.Score != 3 || len(done.Missed) != 3 {
		t.Fatalf("score %d missed %v", done.Score, done.Missed)
	}
	if _, raw := loadCaseSession(t, f); raw != "" {
		t.Fatal("finished session not removed")
	}
	out := f.sent()
	for _, want := range []string{"Natija: <b>3 / 6</b>", "+15 XP", "«Xatolarim»", caseFilledHTML(cat.CaseDrillByID[done.Missed[0]])} {
		if !strings.Contains(out, want) {
			t.Fatalf("result missing %q:\n%s", want, out)
		}
	}
	if xp := userXP(t, f); xp != 15 {
		t.Fatalf("XP = %d, want 15", xp)
	}
	if n, _ := f.store.CountQuizAttemptsToday(ctx, f.user.ID, CaseAttemptType, time.Now()); n != 1 {
		t.Fatalf("recorded sessions = %d, want 1", n)
	}

	// Pressing "Natija" again pays nothing.
	f.callback(t, "case:next:"+done.Nonce)
	if xp := userXP(t, f); xp != 15 {
		t.Fatalf("second finish changed XP to %d", xp)
	}

	// The three mistakes come back in "Xatolarim".
	f.reset()
	f.callback(t, "case:menu")
	if out := f.sent(); !strings.Contains(out, "Takrorlash kerak: <b>3</b> ta xato") || !strings.Contains(out, "50% to‘g‘ri (3 / 6)") {
		t.Fatalf("menu does not show mistakes and progress:\n%s", out)
	}
	f.callback(t, "case:start:review")
	review, _ := loadCaseSession(t, f)
	if review.Mode != CaseModeReview || len(review.ItemIDs) != 3 {
		t.Fatalf("review session: %+v", review)
	}
	f.reset()
	answerCaseSession(t, f, func(int) bool { return true })
	if !strings.Contains(f.sent(), "Barcha xatolar tuzatildi") {
		t.Fatalf("review result:\n%s", f.sent())
	}
	if left, _ := f.store.CaseReviewItems(ctx, f.user.ID, 10); len(left) != 0 {
		t.Fatalf("mistakes left after review: %v", left)
	}
	if xp := userXP(t, f); xp != 30 {
		t.Fatalf("XP after review = %d, want 30", xp)
	}

	f.reset()
	f.callback(t, "case:start:review")
	if !strings.Contains(f.sent(), "xato qolmadi") {
		t.Fatalf("empty review not explained:\n%s", f.sent())
	}

	// After MaxRewardedCaseSessions sessions in a day, sessions still count but pay no XP.
	for i := 0; i < MaxRewardedCaseSessions-2; i++ {
		if _, err := f.store.RecordQuizAttempt(ctx, f.user.ID, CaseAttemptType, 0, 6, 0, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.callback(t, "case:start:mix")
	if mix, _ := loadCaseSession(t, f); mix.Mode != CaseModeMix || len(mix.ItemIDs) != CaseMixSize {
		t.Fatalf("mix session: %+v", mix)
	}
	f.reset()
	answerCaseSession(t, f, func(int) bool { return true })
	if xp := userXP(t, f); xp != 30 {
		t.Fatalf("XP over the daily cap = %d, want 30", xp)
	}
	if !strings.Contains(f.sent(), fmt.Sprintf("kuniga %d martagacha", MaxRewardedCaseSessions)) {
		t.Fatalf("cap not explained:\n%s", f.sent())
	}
}

func TestPickCaseDrills(t *testing.T) {
	cat, err := curriculum.Load()
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	byID := cat.CaseDrillByID

	ids := PickCaseDrills(cat.CaseDrillsByCase["gen"], "A1", nil, CaseSessionSize, rng)
	levels := map[string]int{}
	for _, id := range ids {
		levels[byID[id].Level]++
	}
	if len(ids) != CaseSessionSize || levels["A1"] != 4 || levels["A2"] != 2 || levels["B1"] != 0 {
		t.Fatalf("A1 learner, genitive: %v", levels)
	}

	// Drills answered right less often come first.
	stats := map[string]db.CaseItemStat{}
	for _, d := range cat.CaseDrillsByCase["acc"] {
		if d.Level == "A1" && d.ID != "cs_acc_02" && d.ID != "cs_acc_04" {
			stats[d.ID] = db.CaseItemStat{Correct: 3}
		}
	}
	ids = PickCaseDrills(cat.CaseDrillsByCase["acc"], "A1", stats, 2, rng)
	if got := strings.Join(ids, ","); got != "cs_acc_02,cs_acc_04" && got != "cs_acc_04,cs_acc_02" {
		t.Fatalf("least practised drills not first: %v", ids)
	}

	// B1 learners (and unknown levels) draw from every level.
	for _, level := range []string{"B1", "C2"} {
		ids = PickCaseDrills(cat.CaseDrills, level, nil, len(cat.CaseDrills), rng)
		if len(ids) != len(cat.CaseDrills) {
			t.Fatalf("%s: got %d of %d drills", level, len(ids), len(cat.CaseDrills))
		}
	}
}

func TestCaseRuleCardsFitInOneMessage(t *testing.T) {
	cat, err := curriculum.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, gc := range cat.Cases {
		text := caseRuleText(gc)
		if n := utf8.RuneCountInString(text); n > 3800 {
			t.Errorf("%s: rule card has %d runes", gc.ID, n)
		}
		if last := gc.Examples[len(gc.Examples)-1]; !strings.Contains(text, last.Uz) {
			t.Errorf("%s: rule card lost its last example", gc.ID)
		}
	}
}

func TestCaseXP(t *testing.T) {
	if got := CaseXP(6, 0); got != 30 {
		t.Errorf("CaseXP(6, 0) = %d", got)
	}
	if got := CaseXP(6, MaxRewardedCaseSessions); got != 0 {
		t.Errorf("CaseXP over cap = %d", got)
	}
}
