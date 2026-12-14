package curriculum

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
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
}

// Load parses all embedded curriculum JSON files and builds lookup indexes.
func Load() (*Catalog, error) {
	cat := &Catalog{
		LessonsByLevel: make(map[string][]Lesson),
		LessonByID:     make(map[string]Lesson),
		VocabByLevel:   make(map[string][]VocabWord),
		VocabByID:      make(map[string]VocabWord),
		QuizzesByLevel: make(map[string][]QuizQuestion),
		QuizByID:       make(map[string]QuizQuestion),
		DrillsByLevel:  make(map[string][]PronunciationDrill),
	}

	lessonFiles := []string{"data/lessons_a1.json", "data/lessons_a2.json", "data/lessons_b1.json"}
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
