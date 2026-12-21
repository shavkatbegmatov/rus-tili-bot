package curriculum

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// These checks catch the mistakes that are easy to miss when reviewing hand-written lessons:
// a stress mark on the wrong letter or missing, a stressed text that differs from the plain
// one, IDs out of sequence, duplicated words and quiz options, and Uzbek o‘/g‘ typed with an
// ASCII apostrophe.

const (
	acute     = "́"
	ruVowels  = "аеёиоуыэюяАЕЁИОУЫЭЮЯ"
	ruWordSet = `[А-Яа-яЁё\x{0301}-]+`
)

var (
	ruWordRe       = regexp.MustCompile(ruWordSet)
	asciiOkinaRe   = regexp.MustCompile(`[oOgG]'[A-Za-z]`)
	levelPrefixMap = map[string]string{"A1": "a1", "A2": "a2", "B1": "b1", "B2": "b2"}
)

func mustLoad(t *testing.T) *Catalog {
	t.Helper()
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cat
}

// stressProblems reports how stress differs from text with acute accents added: one accent per
// word of two or more syllables (none where ё already marks it), each right after a vowel.
func stressProblems(text, stress string) []string {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(stress) == "" {
		return []string{"empty text or stress"}
	}
	var out []string
	if strings.ReplaceAll(stress, acute, "") != text {
		out = append(out, fmt.Sprintf("stress %q is not text %q with accents", stress, text))
	}
	for _, word := range ruWordRe.FindAllString(stress, -1) {
		runes := []rune(word)
		accents, vowels := 0, 0
		for i, r := range runes {
			if strings.ContainsRune(ruVowels, r) {
				vowels++
			}
			if string(r) == acute {
				accents++
				if i == 0 || !strings.ContainsRune(ruVowels, runes[i-1]) {
					out = append(out, fmt.Sprintf("accent not after a vowel in %q", word))
				}
			}
		}
		hasYo := strings.ContainsAny(word, "ёЁ")
		switch {
		case accents > 1:
			out = append(out, fmt.Sprintf("more than one accent in %q", word))
		case hasYo && accents > 0:
			out = append(out, fmt.Sprintf("%q has ё, which is always stressed, and an accent too", word))
		case vowels >= 2 && accents == 0 && !hasYo:
			out = append(out, fmt.Sprintf("no stress mark in %q", word))
		}
	}
	return out
}

func checkStress(t *testing.T, where, text, stress string) {
	t.Helper()
	for _, p := range stressProblems(text, stress) {
		t.Errorf("%s: %s", where, p)
	}
}

func TestStressProblemsCatchesMistakes(t *testing.T) {
	good := [][2]string{
		{"Мне нужно позвонить врачу.", "Мне ну́жно позвони́ть врачу́."},
		{"Вы говорите по-русски?", "Вы говори́те по-ру́сски?"},
		{"Где ты живёшь?", "Где ты живёшь?"},
	}
	for _, c := range good {
		if p := stressProblems(c[0], c[1]); len(p) != 0 {
			t.Errorf("%q: unexpected %v", c[1], p)
		}
	}
	bad := [][2]string{
		{"Мне нужно позвонить.", "Мне нужно позвони́ть."},      // missing accent
		{"Мне нужно позвонить.", "Мне ну́жно по́звони́ть."},    // two accents in a word
		{"Мне нужно позвонить.", "Мне нж́но позвони́ть."},      // text differs
		{"Мне нужно позвонить.", "Мне ну́жно позвон́ить."},     // accent after a consonant
		{"Где ты живёшь?", "Где ты живё́шь?"},                  // ё plus an accent
		{"Я весь вечер писал. (НСВ)", "Я весь ве́чер писа́л."}, // note left in the text
	}
	for _, c := range bad {
		if p := stressProblems(c[0], c[1]); len(p) == 0 {
			t.Errorf("%q: mistake not caught", c[1])
		}
	}
}

func nonEmpty(t *testing.T, where string, fields map[string]string) {
	t.Helper()
	for name, v := range fields {
		if strings.TrimSpace(v) == "" {
			t.Errorf("%s: empty %s", where, name)
		}
	}
}

func TestLessonsContent(t *testing.T) {
	cat := mustLoad(t)
	for level, prefix := range levelPrefixMap {
		for i, l := range cat.LessonsByLevel[level] {
			want := fmt.Sprintf("%s_%02d", prefix, i+1)
			if l.ID != want || l.Order != i+1 || l.Level != level {
				t.Errorf("lesson %s (order %d, level %s): want id %s, order %d", l.ID, l.Order, l.Level, want, i+1)
			}
			nonEmpty(t, l.ID, map[string]string{"title_uz": l.TitleUz, "title_ru": l.TitleRu, "summary_uz": l.SummaryUz})
			if l.XPReward <= 0 {
				t.Errorf("%s: xp_reward must be positive", l.ID)
			}
			if len(l.GrammarSections) < 2 || len(l.Dialogue) < 3 || len(l.PracticePhrases) < 3 {
				t.Errorf("%s: want >= 2 grammar sections, >= 3 dialogue lines and >= 3 practice phrases", l.ID)
			}
			for si, s := range l.GrammarSections {
				where := fmt.Sprintf("%s section %d", l.ID, si+1)
				nonEmpty(t, where, map[string]string{"heading": s.Heading, "explanation_uz": s.ExplanationUz})
				if len(s.Examples) < 2 {
					t.Errorf("%s: want >= 2 examples", where)
				}
				for ei, ex := range s.Examples {
					w := fmt.Sprintf("%s example %d", where, ei+1)
					nonEmpty(t, w, map[string]string{"phonetic": ex.Phonetic, "uz": ex.Uz})
					checkStress(t, w, ex.Ru, ex.Stress)
				}
			}
			for di, d := range l.Dialogue {
				nonEmpty(t, fmt.Sprintf("%s dialogue %d", l.ID, di+1), map[string]string{"speaker": d.Speaker, "ru": d.Ru, "uz": d.Uz})
			}
			for pi, p := range l.PracticePhrases {
				w := fmt.Sprintf("%s practice %d", l.ID, pi+1)
				nonEmpty(t, w, map[string]string{"uz": p.Uz})
				checkStress(t, w, p.Ru, p.Stress)
			}
		}
	}
}

func TestVocabularyContent(t *testing.T) {
	cat := mustLoad(t)
	next := map[string]int{}
	seen := map[string]string{}
	for _, w := range cat.AllVocab {
		prefix, ok := levelPrefixMap[w.Level]
		if !ok {
			t.Errorf("%s: unknown level %q", w.ID, w.Level)
			continue
		}
		next[w.Level]++
		if want := fmt.Sprintf("w_%s_%02d", prefix, next[w.Level]); w.ID != want {
			t.Errorf("word %s: want id %s (ids go in order within a level)", w.ID, want)
		}
		nonEmpty(t, w.ID, map[string]string{
			"topic": w.Topic, "phonetic": w.Phonetic, "uz": w.Uz, "pos": w.POS,
			"example_ru": w.ExampleRu, "example_uz": w.ExampleUz,
		})
		checkStress(t, w.ID, w.Ru, w.Stress)
		key := strings.ToLower(w.Ru)
		if other, dup := seen[key]; dup {
			t.Errorf("%s: %q is already %s", w.ID, w.Ru, other)
		}
		seen[key] = w.ID
	}
}

func checkQuestion(t *testing.T, q QuizQuestion) {
	t.Helper()
	nonEmpty(t, q.ID, map[string]string{"prompt_uz": q.PromptUz, "prompt_ru": q.PromptRu, "explanation_uz": q.ExplanationUz})
	if len(q.Options) != 4 {
		t.Errorf("%s: want 4 options, got %d", q.ID, len(q.Options))
	}
	opts := map[string]bool{}
	for _, o := range q.Options {
		if strings.TrimSpace(o) == "" || opts[o] {
			t.Errorf("%s: empty or repeated option %q", q.ID, o)
		}
		opts[o] = true
	}
	if q.CorrectIndex < 0 || q.CorrectIndex >= len(q.Options) {
		t.Errorf("%s: correct_index %d out of range", q.ID, q.CorrectIndex)
	}
}

func TestQuizzesAndDrillsContent(t *testing.T) {
	cat := mustLoad(t)
	for i, q := range cat.PlacementQuestions {
		if want := fmt.Sprintf("pl_%02d", i+1); q.ID != want {
			t.Errorf("placement %s: want id %s", q.ID, want)
		}
		checkQuestion(t, q)
	}
	for level, prefix := range levelPrefixMap {
		for i, q := range cat.QuizzesByLevel[level] {
			if want := fmt.Sprintf("q_%s_%02d", prefix, i+1); q.ID != want {
				t.Errorf("question %s: want id %s", q.ID, want)
			}
			checkQuestion(t, q)
		}
		for i, d := range cat.DrillsByLevel[level] {
			if want := fmt.Sprintf("pr_%s_%02d", prefix, i+1); d.ID != want {
				t.Errorf("drill %s: want id %s", d.ID, want)
			}
			nonEmpty(t, d.ID, map[string]string{"uz": d.Uz, "focus_tip_uz": d.FocusTipUz})
			checkStress(t, d.ID, d.Ru, d.Stress)
		}
	}
}

func TestUzbekTextUsesProperApostrophe(t *testing.T) {
	entries, err := dataFS.ReadDir("data")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw, err := dataFS.ReadFile("data/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, loc := range asciiOkinaRe.FindAllIndex(raw, -1) {
			from, to := max(0, loc[0]-30), min(len(raw), loc[1]+20)
			t.Errorf("%s: write o‘/g‘ with ‘ (U+2018), not ': …%s…", e.Name(), raw[from:to])
		}
	}
}

var rolePlayIDRe = regexp.MustCompile(`^rp_[a-z]+$`)

func TestRolePlaysContent(t *testing.T) {
	cat := mustLoad(t)
	if len(cat.RolePlays) == 0 {
		t.Fatal("no role-plays loaded")
	}
	perLevel := map[string]int{}
	for _, rp := range cat.RolePlays {
		if !rolePlayIDRe.MatchString(rp.ID) {
			t.Errorf("role-play %q: id must look like rp_<name> (it is also the AI history mode)", rp.ID)
		}
		if _, ok := levelPrefixMap[rp.Level]; !ok {
			t.Errorf("%s: unknown level %q", rp.ID, rp.Level)
		}
		perLevel[rp.Level]++
		nonEmpty(t, rp.ID, map[string]string{
			"emoji": rp.Emoji, "title_uz": rp.TitleUz, "role_uz": rp.RoleUz, "role_ru": rp.RoleRu,
			"setting_uz": rp.SettingUz, "persona_ru": rp.PersonaRu, "opening_ru": rp.OpeningRu, "opening_uz": rp.OpeningUz,
		})
		if len(rp.GoalsUz) < 3 {
			t.Errorf("%s: want at least 3 goals, got %d", rp.ID, len(rp.GoalsUz))
		}
		for i, g := range rp.GoalsUz {
			nonEmpty(t, fmt.Sprintf("%s goal %d", rp.ID, i+1), map[string]string{"goal": g})
		}
		if len(rp.Phrases) < 3 {
			t.Errorf("%s: want at least 3 phrases, got %d", rp.ID, len(rp.Phrases))
		}
		for i, p := range rp.Phrases {
			where := fmt.Sprintf("%s phrase %d", rp.ID, i+1)
			nonEmpty(t, where, map[string]string{"uz": p.Uz})
			checkStress(t, where, p.Ru, p.Stress)
		}
	}
	for level := range levelPrefixMap {
		if perLevel[level] == 0 {
			t.Errorf("level %s has no role-play", level)
		}
	}
}

// caseOrder is the traditional order of the six Russian cases, as the trainer lists them.
var caseOrder = []string{"nom", "gen", "dat", "acc", "ins", "prep"}

func TestCaseTrainerContent(t *testing.T) {
	cat := mustLoad(t)
	if len(cat.Cases) != len(caseOrder) {
		t.Fatalf("want %d cases, got %d", len(caseOrder), len(cat.Cases))
	}
	for i, gc := range cat.Cases {
		if gc.ID != caseOrder[i] {
			t.Errorf("case %d: want id %s, got %s", i+1, caseOrder[i], gc.ID)
		}
		nonEmpty(t, gc.ID, map[string]string{
			"emoji": gc.Emoji, "name_ru": gc.NameRu, "name_uz": gc.NameUz, "short_uz": gc.ShortUz,
			"questions_ru": gc.QuestionsRu, "summary_uz": gc.SummaryUz,
		})
		if len(gc.UsesUz) < 3 || len(gc.EndingsUz) < 3 || len(gc.Examples) < 2 {
			t.Errorf("%s: want at least 3 uses, 3 endings and 2 examples", gc.ID)
		}
		for j, ex := range gc.Examples {
			where := fmt.Sprintf("case %s example %d", gc.ID, j+1)
			nonEmpty(t, where, map[string]string{"uz": ex.Uz})
			checkStress(t, where, ex.Ru, ex.Stress)
		}
	}

	positions := map[int]int{}
	for _, id := range caseOrder {
		drills := cat.CaseDrillsByCase[id]
		// A case session asks 6 questions; A1 learners need enough of their own level too.
		if len(drills) < 8 {
			t.Errorf("case %s: want at least 8 drills, got %d", id, len(drills))
		}
		perLevel := map[string]int{}
		for i, d := range drills {
			if want := fmt.Sprintf("cs_%s_%02d", id, i+1); d.ID != want {
				t.Errorf("drill %s: want id %s", d.ID, want)
			}
			if _, ok := levelPrefixMap[d.Level]; !ok {
				t.Errorf("%s: unknown level %q", d.ID, d.Level)
			}
			perLevel[d.Level]++
			nonEmpty(t, d.ID, map[string]string{"base": d.Base, "uz": d.Uz, "explanation_uz": d.ExplanationUz})
			if n := strings.Count(d.SentenceRu, CaseDrillGap); n != 1 {
				t.Errorf("%s: sentence %q must have exactly one gap, has %d", d.ID, d.SentenceRu, n)
			}
			if strings.Contains(d.Uz, CaseDrillGap) {
				t.Errorf("%s: translation has a gap", d.ID)
			}
			if len(d.Options) != 4 {
				t.Errorf("%s: want 4 options, got %d", d.ID, len(d.Options))
			}
			seen := map[string]bool{}
			for _, o := range d.Options {
				if strings.TrimSpace(o) == "" || seen[o] || !ruWordRe.MatchString(o) {
					t.Errorf("%s: empty, repeated or non-Russian option %q", d.ID, o)
				}
				seen[o] = true
			}
			if d.Answer() == "" {
				t.Errorf("%s: correct_index %d out of range", d.ID, d.CorrectIndex)
			}
			// Nominative drills practise the plural, so the answer must differ from the given word.
			if id == "nom" && d.Answer() == d.Base {
				t.Errorf("%s: nominative answer equals the given word %q", d.ID, d.Base)
			}
			positions[d.CorrectIndex]++
		}
		if perLevel["A1"] == 0 {
			t.Errorf("case %s has no A1 drill", id)
		}
	}
	// Correct answers spread over all four buttons, so the position gives nothing away.
	for pos := 0; pos < 4; pos++ {
		if share := float64(positions[pos]) / float64(len(cat.CaseDrills)); share < 0.15 || share > 0.35 {
			t.Errorf("correct answer at button %d in %.0f%% of drills", pos+1, share*100)
		}
	}
}

var verbTopicOrder = []string{"conj1", "conj2", "irreg", "aspect", "motion"}

func TestVerbTrainerContent(t *testing.T) {
	cat := mustLoad(t)
	if len(cat.Verbs) != len(verbTopicOrder) {
		t.Fatalf("want %d verb topics, got %d", len(verbTopicOrder), len(cat.Verbs))
	}
	for i, vt := range cat.Verbs {
		if vt.ID != verbTopicOrder[i] {
			t.Errorf("verb topic %d: want id %s, got %s", i+1, verbTopicOrder[i], vt.ID)
		}
		nonEmpty(t, vt.ID, map[string]string{
			"emoji": vt.Emoji, "name_ru": vt.NameRu, "name_uz": vt.NameUz, "short_uz": vt.ShortUz, "summary_uz": vt.SummaryUz,
		})
		if len(vt.UsesUz) < 3 || len(vt.PatternsUz) < 4 || len(vt.Examples) < 2 {
			t.Errorf("%s: want >= 3 uses, >= 4 patterns and >= 2 examples", vt.ID)
		}
		for j, ex := range vt.Examples {
			where := fmt.Sprintf("verb %s example %d", vt.ID, j+1)
			nonEmpty(t, where, map[string]string{"uz": ex.Uz})
			checkStress(t, where, ex.Ru, ex.Stress)
		}
	}

	positions := map[int]int{}
	for _, id := range verbTopicOrder {
		drills := cat.VerbDrillsByTopic[id]
		if len(drills) < 10 {
			t.Errorf("verb topic %s: want >= 10 drills, got %d", id, len(drills))
		}
		perLevel := map[string]int{}
		for i, d := range drills {
			if want := fmt.Sprintf("vb_%s_%02d", id, i+1); d.ID != want {
				t.Errorf("verb drill %s: want id %s", d.ID, want)
			}
			if _, ok := levelPrefixMap[d.Level]; !ok {
				t.Errorf("%s: unknown level %q", d.ID, d.Level)
			}
			perLevel[d.Level]++
			nonEmpty(t, d.ID, map[string]string{"base": d.Base, "uz": d.Uz, "explanation_uz": d.ExplanationUz})
			if n := strings.Count(d.SentenceRu, CaseDrillGap); n != 1 {
				t.Errorf("%s: sentence %q must have exactly one gap", d.ID, d.SentenceRu)
			}
			if len(d.Options) != 4 {
				t.Errorf("%s: want 4 options, got %d", d.ID, len(d.Options))
			}
			seen := map[string]bool{}
			for _, o := range d.Options {
				if strings.TrimSpace(o) == "" || seen[o] || !ruWordRe.MatchString(o) {
					t.Errorf("%s: empty, repeated or non-Russian option %q", d.ID, o)
				}
				seen[o] = true
			}
			if d.Answer() == "" {
				t.Errorf("%s: correct_index %d out of range", d.ID, d.CorrectIndex)
			}
			positions[d.CorrectIndex]++
		}
		if perLevel["A1"] == 0 {
			t.Errorf("verb topic %s has no A1 drill", id)
		}
	}
	for pos := 0; pos < 4; pos++ {
		if share := float64(positions[pos]) / float64(len(cat.VerbDrills)); share < 0.15 || share > 0.35 {
			t.Errorf("verb correct answer at button %d in %.0f%% of drills", pos+1, share*100)
		}
	}
}

func TestStoriesContent(t *testing.T) {
	cat := mustLoad(t)
	if len(cat.Stories) < 12 {
		t.Fatalf("want >= 12 stories, got %d", len(cat.Stories))
	}
	perLevel := map[string]int{}
	for _, st := range cat.Stories {
		if _, ok := levelPrefixMap[st.Level]; !ok {
			t.Errorf("%s: unknown level %q", st.ID, st.Level)
		}
		perLevel[st.Level]++
		nonEmpty(t, st.ID, map[string]string{"emoji": st.Emoji, "title_ru": st.TitleRu, "title_uz": st.TitleUz, "summary_uz": st.SummaryUz})
		if st.XPReward <= 0 || len(st.Paragraphs) < 3 || len(st.Glossary) < 5 || len(st.Questions) < 3 {
			t.Errorf("%s: invalid story counts/xp", st.ID)
		}
		for i, p := range st.Paragraphs {
			w := fmt.Sprintf("%s p%d", st.ID, i+1)
			nonEmpty(t, w, map[string]string{"uz": p.Uz})
			checkStress(t, w, p.Ru, p.Stress)
		}
		for i, g := range st.Glossary {
			w := fmt.Sprintf("%s g%d", st.ID, i+1)
			nonEmpty(t, w, map[string]string{"uz": g.Uz})
			checkStress(t, w, g.Ru, g.Stress)
		}
		for _, q := range st.Questions {
			nonEmpty(t, q.ID, map[string]string{"prompt_uz": q.PromptUz, "explanation_uz": q.ExplanationUz})
			if len(q.Options) != 4 || q.CorrectIndex < 0 || q.CorrectIndex >= 4 {
				t.Errorf("%s: invalid options/correct_index", q.ID)
			}
		}
	}
	for lvl := range levelPrefixMap {
		if perLevel[lvl] < 3 {
			t.Errorf("level %s has %d stories, want >= 3", lvl, perLevel[lvl])
		}
	}
}
