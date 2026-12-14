package curriculum

import "testing"

func TestLoadCatalogIntegrity(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	for _, lvl := range []string{"A1", "A2", "B1"} {
		lessons := cat.LessonsByLevel[lvl]
		if len(lessons) < 4 {
			t.Fatalf("expected >= 4 lessons for %s, got %d", lvl, len(lessons))
		}
		for _, l := range lessons {
			if l.TitleUz == "" || len(l.GrammarSections) == 0 || len(l.Dialogue) == 0 {
				t.Fatalf("lesson %s missing required sections", l.ID)
			}
		}
		if len(cat.QuizzesByLevel[lvl]) < 10 {
			t.Fatalf("expected >= 10 quiz questions for %s, got %d", lvl, len(cat.QuizzesByLevel[lvl]))
		}
		if len(cat.DrillsByLevel[lvl]) < 3 {
			t.Fatalf("expected >= 3 pronunciation drills for %s, got %d", lvl, len(cat.DrillsByLevel[lvl]))
		}
	}

	if len(cat.AllVocab) < 90 {
		t.Fatalf("expected >= 90 vocabulary words, got %d", len(cat.AllVocab))
	}
	if len(cat.PlacementQuestions) != 12 {
		t.Fatalf("expected 12 placement questions, got %d", len(cat.PlacementQuestions))
	}

	for id, q := range cat.QuizByID {
		if q.CorrectIndex < 0 || q.CorrectIndex >= len(q.Options) {
			t.Fatalf("quiz %s has invalid correct_index %d", id, q.CorrectIndex)
		}
	}
}
