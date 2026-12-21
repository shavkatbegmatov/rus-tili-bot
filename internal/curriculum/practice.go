package curriculum

import (
	"math/rand"
	"strings"
	"unicode"
)

// ListeningItem is a single audio-to-Uzbek multiple-choice item drawn from the curriculum.
type ListeningItem struct {
	ID           string   `json:"id"`
	Level        string   `json:"level"`
	Ru           string   `json:"ru"`     // exact TTS phrase (exists in Catalog.IsTTSPhrase)
	Stress       string   `json:"stress"` // shown after answering
	Uz           string   `json:"uz"`
	Options      []string `json:"options"`       // 4 Uzbek options
	CorrectIndex int      `json:"correct_index"` // 0..3
}

// BuilderItem is a sentence-assembly drill drawn from curated PracticePhrases.
type BuilderItem struct {
	ID     string   `json:"id"`
	Level  string   `json:"level"`
	Ru     string   `json:"ru"`
	Stress string   `json:"stress"`
	Uz     string   `json:"uz"`
	Tokens []string `json:"tokens"` // shuffled words (without surrounding punctuation)
}

// NormalizeSentence strips punctuation and lowercases text for lenient builder answer comparison.
func NormalizeSentence(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else if b.Len() > 0 {
			space = true
		}
	}
	return b.String()
}

// SplitSentenceTokens extracts display word tokens from a Russian phrase (stripping outer punctuation).
func SplitSentenceTokens(s string) []string {
	raw := strings.Fields(s)
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		clean := strings.Trim(tok, ".,!?;:«»\"'()—–…")
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out
}

// ListeningPool returns all Listening-eligible items at or below level (falling back to all levels).
func (c *Catalog) ListeningPool(level string) []ListeningItem {
	type rawItem struct {
		id, level, ru, stress, uz string
	}
	var all, fit []rawItem
	for _, l := range c.AllLessons {
		for i, p := range l.PracticePhrases {
			if p.Ru == "" || p.Uz == "" {
				continue
			}
			item := rawItem{
				id:     l.ID + "_p_" + itoa(i+1),
				level:  l.Level,
				ru:     p.Ru,
				stress: p.Stress,
				uz:     p.Uz,
			}
			all = append(all, item)
			if l.Level == level {
				fit = append(fit, item)
			}
		}
	}
	for _, w := range c.AllVocab {
		if w.Ru == "" || w.Uz == "" {
			continue
		}
		item := rawItem{
			id:     w.ID,
			level:  w.Level,
			ru:     w.Ru,
			stress: w.Stress,
			uz:     w.Uz,
		}
		all = append(all, item)
		if w.Level == level {
			fit = append(fit, item)
		}
	}
	if len(fit) < 5 {
		fit = all
	}
	out := make([]ListeningItem, 0, len(fit))
	for _, r := range fit {
		out = append(out, ListeningItem{
			ID:     r.id,
			Level:  r.level,
			Ru:     r.ru,
			Stress: r.stress,
			Uz:     r.uz,
		})
	}
	return out
}

// PickListeningItems returns up to n randomized listening items with 4 distinct Uzbek options each.
func (c *Catalog) PickListeningItems(level string, n int, rng *rand.Rand) []ListeningItem {
	pool := c.ListeningPool(level)
	if len(pool) == 0 || n <= 0 {
		return []ListeningItem{}
	}
	allPool := c.ListeningPool("")
	uzSet := make([]string, 0, len(allPool))
	seenUz := make(map[string]bool, len(allPool))
	for _, p := range allPool {
		if !seenUz[p.Uz] {
			seenUz[p.Uz] = true
			uzSet = append(uzSet, p.Uz)
		}
	}

	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if n > len(pool) {
		n = len(pool)
	}
	out := make([]ListeningItem, 0, n)
	for i := 0; i < n; i++ {
		item := pool[i]
		opts := []string{item.Uz}
		used := map[string]bool{item.Uz: true}
		distractors := append([]string(nil), uzSet...)
		rng.Shuffle(len(distractors), func(a, b int) { distractors[a], distractors[b] = distractors[b], distractors[a] })
		for _, d := range distractors {
			if len(opts) >= 4 {
				break
			}
			if !used[d] {
				used[d] = true
				opts = append(opts, d)
			}
		}
		rng.Shuffle(len(opts), func(a, b int) { opts[a], opts[b] = opts[b], opts[a] })
		item.Options = opts
		for idx, o := range opts {
			if o == item.Uz {
				item.CorrectIndex = idx
				break
			}
		}
		out = append(out, item)
	}
	return out
}

// ListeningByID looks up a listening item by its deterministic ID.
func (c *Catalog) ListeningByID(id string) (ListeningItem, bool) {
	if w, ok := c.VocabByID[id]; ok {
		return ListeningItem{ID: w.ID, Level: w.Level, Ru: w.Ru, Stress: w.Stress, Uz: w.Uz}, true
	}
	for _, p := range c.ListeningPool("") {
		if p.ID == id {
			return p, true
		}
	}
	return ListeningItem{}, false
}

// BuilderPool returns curated 3..7 word phrases suitable for sentence building.
func (c *Catalog) BuilderPool(level string) []BuilderItem {
	var all, fit []BuilderItem
	for _, l := range c.AllLessons {
		for i, p := range l.PracticePhrases {
			toks := SplitSentenceTokens(p.Ru)
			if len(toks) < 3 || len(toks) > 7 {
				continue
			}
			item := BuilderItem{
				ID:     l.ID + "_p_" + itoa(i+1),
				Level:  l.Level,
				Ru:     p.Ru,
				Stress: p.Stress,
				Uz:     p.Uz,
				Tokens: toks,
			}
			all = append(all, item)
			if l.Level == level {
				fit = append(fit, item)
			}
		}
	}
	if len(fit) < 5 {
		return all
	}
	return fit
}

// PickBuilderItems returns up to n randomized sentence-builder items with shuffled tokens.
func (c *Catalog) PickBuilderItems(level string, n int, rng *rand.Rand) []BuilderItem {
	pool := c.BuilderPool(level)
	if len(pool) == 0 || n <= 0 {
		return []BuilderItem{}
	}
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if n > len(pool) {
		n = len(pool)
	}
	out := make([]BuilderItem, 0, n)
	for i := 0; i < n; i++ {
		item := pool[i]
		toks := append([]string(nil), item.Tokens...)
		target := NormalizeSentence(strings.Join(toks, " "))
		// Shuffle up to 5 times so tokens don't accidentally stay in original order.
		for attempt := 0; attempt < 5; attempt++ {
			rng.Shuffle(len(toks), func(a, b int) { toks[a], toks[b] = toks[b], toks[a] })
			if NormalizeSentence(strings.Join(toks, " ")) != target {
				break
			}
		}
		item.Tokens = toks
		out = append(out, item)
	}
	return out
}

// BuilderByID looks up a builder item by ID across all levels.
func (c *Catalog) BuilderByID(id string) (BuilderItem, bool) {
	for _, b := range c.BuilderPool("") {
		if b.ID == id {
			return b, true
		}
	}
	return BuilderItem{}, false
}

// DictationItem is an audio-to-typed-Russian active recall exercise.
type DictationItem struct {
	ID     string `json:"id"`
	Level  string `json:"level"`
	Ru     string `json:"ru"`
	Stress string `json:"stress"`
	Uz     string `json:"uz"`
}

// DictationPool returns curated phrases and words eligible for dictation practice at level.
func (c *Catalog) DictationPool(level string) []DictationItem {
	var all, fit []DictationItem
	for _, l := range c.AllLessons {
		for i, p := range l.PracticePhrases {
			if p.Ru == "" {
				continue
			}
			it := DictationItem{
				ID:     l.ID + "_p_" + itoa(i+1),
				Level:  l.Level,
				Ru:     p.Ru,
				Stress: p.Stress,
				Uz:     p.Uz,
			}
			all = append(all, it)
			if l.Level == level {
				fit = append(fit, it)
			}
		}
	}
	if len(fit) < 5 {
		return all
	}
	return fit
}

// PickDictationItems returns up to n randomized dictation items for level.
func (c *Catalog) PickDictationItems(level string, n int, rng *rand.Rand) []DictationItem {
	pool := c.DictationPool(level)
	if len(pool) == 0 || n <= 0 {
		return []DictationItem{}
	}
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if n > len(pool) {
		n = len(pool)
	}
	return pool[:n]
}

// DictationByID looks up a dictation item by ID across all levels.
func (c *Catalog) DictationByID(id string) (DictationItem, bool) {
	for _, it := range c.DictationPool("") {
		if it.ID == id {
			return it, true
		}
	}
	return DictationItem{}, false
}

// CheckDictation compares typed Russian text against expected. It ignores case and punctuation,
// and treats ё/е equivalence as exact (while reporting exact=false, near=true if only ё/е differed).
func CheckDictation(given, expected string) (correct bool, near bool) {
	g := NormalizeSentence(given)
	e := NormalizeSentence(expected)
	if g == "" {
		return false, false
	}
	if g == e {
		return true, false
	}
	if strings.ReplaceAll(g, "ё", "е") == strings.ReplaceAll(e, "ё", "е") {
		return true, true
	}
	return false, false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
