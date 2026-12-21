package curriculum

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed data/*.json
var dataFS embed.FS

// Catalog holds the immutable, indexed A1–B1 Russian curriculum loaded at startup.
type Catalog struct {
	LessonsByLevel      map[string][]Lesson
	LessonByID          map[string]Lesson
	AllLessons          []Lesson
	VocabByLevel        map[string][]VocabWord
	VocabByID           map[string]VocabWord
	AllVocab            []VocabWord
	PlacementQuestions  []QuizQuestion
	QuizzesByLevel      map[string][]QuizQuestion
	AllQuizzes          []QuizQuestion
	QuizByID            map[string]QuizQuestion
	PronunciationDrills []PronunciationDrill
	DrillsByLevel       map[string][]PronunciationDrill
	RolePlays           []RolePlay
	RolePlayByID        map[string]RolePlay
	Cases               []GrammarCase
	CaseByID            map[string]GrammarCase
	CaseDrills          []CaseDrill
	CaseDrillByID       map[string]CaseDrill
	CaseDrillsByCase    map[string][]CaseDrill
	Verbs               []VerbTopic
	VerbByID            map[string]VerbTopic
	VerbDrills          []VerbDrill
	VerbDrillByID       map[string]VerbDrill
	VerbDrillsByTopic   map[string][]VerbDrill
	Stories             []Story
	StoryByID           map[string]Story
	StoriesByLevel      map[string][]Story

	// ttsPhrases is the finite set of curriculum Russian texts the Mini App may synthesize.
	ttsPhrases map[string]struct{}
}

// IsTTSPhrase reports whether text is one of the curriculum's Russian phrases
// (lesson examples, dialogue, practice phrases, vocabulary, drills).
func (c *Catalog) IsTTSPhrase(text string) bool {
	_, ok := c.ttsPhrases[strings.TrimSpace(text)]
	return ok
}

func (c *Catalog) addTTSPhrases(texts ...string) {
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			c.ttsPhrases[t] = struct{}{}
		}
	}
}

func (c *Catalog) buildTTSPhrases() {
	c.ttsPhrases = make(map[string]struct{})
	for _, l := range c.AllLessons {
		for _, sec := range l.GrammarSections {
			for _, ex := range sec.Examples {
				c.addTTSPhrases(ex.Ru, ex.Stress)
			}
		}
		for _, d := range l.Dialogue {
			c.addTTSPhrases(d.Ru)
		}
		for _, p := range l.PracticePhrases {
			c.addTTSPhrases(p.Ru, p.Stress)
		}
	}
	for _, w := range c.AllVocab {
		c.addTTSPhrases(w.Ru, w.Stress, w.ExampleRu)
	}
	for _, d := range c.PronunciationDrills {
		c.addTTSPhrases(d.Ru, d.Stress)
	}
	for _, rp := range c.RolePlays {
		c.addTTSPhrases(rp.OpeningRu)
		for _, p := range rp.Phrases {
			c.addTTSPhrases(p.Ru, p.Stress)
		}
	}
	for _, gc := range c.Cases {
		for _, ex := range gc.Examples {
			c.addTTSPhrases(ex.Ru, ex.Stress)
		}
	}
	for _, d := range c.CaseDrills {
		c.addTTSPhrases(d.Filled(d.Answer()))
	}
	for _, vt := range c.Verbs {
		for _, ex := range vt.Examples {
			c.addTTSPhrases(ex.Ru, ex.Stress)
		}
	}
	for _, d := range c.VerbDrills {
		c.addTTSPhrases(d.Filled(d.Answer()))
	}
	for _, st := range c.Stories {
		for _, p := range st.Paragraphs {
			c.addTTSPhrases(p.Ru, p.Stress)
		}
		for _, g := range st.Glossary {
			c.addTTSPhrases(g.Ru, g.Stress)
		}
	}
}

// Load parses all embedded curriculum JSON files and builds lookup indexes.
func Load() (*Catalog, error) {
	cat := &Catalog{
		LessonsByLevel:   make(map[string][]Lesson),
		LessonByID:       make(map[string]Lesson),
		VocabByLevel:     make(map[string][]VocabWord),
		VocabByID:        make(map[string]VocabWord),
		QuizzesByLevel:   make(map[string][]QuizQuestion),
		QuizByID:         make(map[string]QuizQuestion),
		DrillsByLevel:    make(map[string][]PronunciationDrill),
		RolePlayByID:     make(map[string]RolePlay),
		CaseByID:         make(map[string]GrammarCase),
		CaseDrillByID:    make(map[string]CaseDrill),
		CaseDrillsByCase: make(map[string][]CaseDrill),
		VerbByID:         make(map[string]VerbTopic),
		VerbDrillByID:    make(map[string]VerbDrill),
		VerbDrillsByTopic: make(map[string][]VerbDrill),
		StoryByID:        make(map[string]Story),
		StoriesByLevel:   make(map[string][]Story),
	}

	lessonFiles := []string{"data/lessons_a1.json", "data/lessons_a2.json", "data/lessons_b1.json", "data/lessons_b2.json"}
	for _, path := range lessonFiles {
		var batch []Lesson
		if err := readEmbeddedJSON(path, &batch); err != nil {
			return nil, fmt.Errorf("load %s: %w", path, err)
		}
		for _, l := range batch {
			if _, dup := cat.LessonByID[l.ID]; dup {
				return nil, fmt.Errorf("duplicate lesson id %s", l.ID)
			}
			cat.LessonByID[l.ID] = l
			cat.LessonsByLevel[l.Level] = append(cat.LessonsByLevel[l.Level], l)
			cat.AllLessons = append(cat.AllLessons, l)
		}
	}
	for lvl := range cat.LessonsByLevel {
		sort.Slice(cat.LessonsByLevel[lvl], func(i, j int) bool {
			return cat.LessonsByLevel[lvl][i].Order < cat.LessonsByLevel[lvl][j].Order
		})
	}

	var vocab []VocabWord
	if err := readEmbeddedJSON("data/vocabulary.json", &vocab); err != nil {
		return nil, fmt.Errorf("load vocabulary: %w", err)
	}
	for _, w := range vocab {
		if _, dup := cat.VocabByID[w.ID]; dup {
			return nil, fmt.Errorf("duplicate word id %s", w.ID)
		}
		cat.VocabByID[w.ID] = w
		cat.VocabByLevel[w.Level] = append(cat.VocabByLevel[w.Level], w)
		cat.AllVocab = append(cat.AllVocab, w)
	}

	var qf quizzesFile
	if err := readEmbeddedJSON("data/quizzes.json", &qf); err != nil {
		return nil, fmt.Errorf("load quizzes: %w", err)
	}
	for _, q := range qf.Placement {
		if _, dup := cat.QuizByID[q.ID]; dup {
			return nil, fmt.Errorf("duplicate quiz id %s", q.ID)
		}
		cat.QuizByID[q.ID] = q
		cat.PlacementQuestions = append(cat.PlacementQuestions, q)
	}
	for _, q := range qf.Questions {
		if _, dup := cat.QuizByID[q.ID]; dup {
			return nil, fmt.Errorf("duplicate quiz id %s", q.ID)
		}
		cat.QuizByID[q.ID] = q
		cat.QuizzesByLevel[q.Level] = append(cat.QuizzesByLevel[q.Level], q)
		cat.AllQuizzes = append(cat.AllQuizzes, q)
	}
	for _, d := range qf.PronunciationDrills {
		cat.PronunciationDrills = append(cat.PronunciationDrills, d)
		cat.DrillsByLevel[d.Level] = append(cat.DrillsByLevel[d.Level], d)
	}

	if err := readEmbeddedJSON("data/roleplays.json", &cat.RolePlays); err != nil {
		return nil, fmt.Errorf("load roleplays: %w", err)
	}
	for _, rp := range cat.RolePlays {
		if _, dup := cat.RolePlayByID[rp.ID]; dup {
			return nil, fmt.Errorf("duplicate roleplay id %s", rp.ID)
		}
		cat.RolePlayByID[rp.ID] = rp
	}

	var cf casesFile
	if err := readEmbeddedJSON("data/cases.json", &cf); err != nil {
		return nil, fmt.Errorf("load cases: %w", err)
	}
	cat.Cases = cf.Cases
	for _, gc := range cf.Cases {
		if _, dup := cat.CaseByID[gc.ID]; dup {
			return nil, fmt.Errorf("duplicate case id %s", gc.ID)
		}
		cat.CaseByID[gc.ID] = gc
	}
	for _, d := range cf.Drills {
		if _, dup := cat.CaseDrillByID[d.ID]; dup {
			return nil, fmt.Errorf("duplicate case drill id %s", d.ID)
		}
		if _, ok := cat.CaseByID[d.Case]; !ok {
			return nil, fmt.Errorf("case drill %s: unknown case %q", d.ID, d.Case)
		}
		cat.CaseDrillByID[d.ID] = d
		cat.CaseDrillsByCase[d.Case] = append(cat.CaseDrillsByCase[d.Case], d)
		cat.CaseDrills = append(cat.CaseDrills, d)
	}

	var vf verbsFile
	if err := readEmbeddedJSON("data/verbs.json", &vf); err != nil {
		return nil, fmt.Errorf("load verbs: %w", err)
	}
	cat.Verbs = vf.Topics
	for _, vt := range vf.Topics {
		if _, dup := cat.VerbByID[vt.ID]; dup {
			return nil, fmt.Errorf("duplicate verb topic id %s", vt.ID)
		}
		cat.VerbByID[vt.ID] = vt
	}
	for _, d := range vf.Drills {
		if _, dup := cat.VerbDrillByID[d.ID]; dup {
			return nil, fmt.Errorf("duplicate verb drill id %s", d.ID)
		}
		if _, ok := cat.VerbByID[d.Topic]; !ok {
			return nil, fmt.Errorf("verb drill %s: unknown topic %q", d.ID, d.Topic)
		}
		cat.VerbDrillByID[d.ID] = d
		cat.VerbDrillsByTopic[d.Topic] = append(cat.VerbDrillsByTopic[d.Topic], d)
		cat.VerbDrills = append(cat.VerbDrills, d)
	}

	if err := readEmbeddedJSON("data/stories.json", &cat.Stories); err != nil {
		return nil, fmt.Errorf("load stories: %w", err)
	}
	for _, st := range cat.Stories {
		if _, dup := cat.StoryByID[st.ID]; dup {
			return nil, fmt.Errorf("duplicate story id %s", st.ID)
		}
		cat.StoryByID[st.ID] = st
		cat.StoriesByLevel[st.Level] = append(cat.StoriesByLevel[st.Level], st)
	}

	cat.buildTTSPhrases()
	return cat, nil
}

// VocabIDsForLevel returns ordered word IDs for a level, falling back to all levels if empty.
func (c *Catalog) VocabIDsForLevel(level string) []string {
	list := c.VocabByLevel[level]
	if len(list) == 0 {
		list = c.AllVocab
	}
	ids := make([]string, 0, len(list))
	for _, w := range list {
		ids = append(ids, w.ID)
	}
	return ids
}

func readEmbeddedJSON(path string, target any) error {
	raw, err := dataFS.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}
