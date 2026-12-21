package webapi

import (
	"math/rand"
	"net/http"
	"strings"
	"time"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

const (
	examDurationSec = 600
	examPassPct     = 75
)

type examPublicQuestion struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // quiz | case | verb
	PromptUz string   `json:"prompt_uz"`
	PromptRu string   `json:"prompt_ru"`
	Options  []string `json:"options"`
}

func normalizeExamLevel(lvl, fallback string) string {
	switch strings.ToUpper(strings.TrimSpace(lvl)) {
	case "A1", "A2", "B1", "B2":
		return strings.ToUpper(strings.TrimSpace(lvl))
	}
	switch strings.ToUpper(strings.TrimSpace(fallback)) {
	case "A1", "A2", "B1", "B2":
		return strings.ToUpper(strings.TrimSpace(fallback))
	}
	return "A1"
}

func (s *Server) handleStartExam(w http.ResponseWriter, r *http.Request, user db.User) {
	level := normalizeExamLevel(r.URL.Query().Get("level"), user.Level)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	quizPool := append([]curriculum.QuizQuestion(nil), s.catalog.QuizzesByLevel[level]...)
	if len(quizPool) < 10 {
		quizPool = append([]curriculum.QuizQuestion(nil), s.catalog.AllQuizzes...)
	}
	rng.Shuffle(len(quizPool), func(i, j int) { quizPool[i], quizPool[j] = quizPool[j], quizPool[i] })
	if len(quizPool) > 10 {
		quizPool = quizPool[:10]
	}

	casePool := make([]curriculum.CaseDrill, 0, len(s.catalog.CaseDrills))
	for _, d := range s.catalog.CaseDrills {
		if d.Level == level {
			casePool = append(casePool, d)
		}
	}
	if len(casePool) < 3 {
		casePool = append([]curriculum.CaseDrill(nil), s.catalog.CaseDrills...)
	}
	rng.Shuffle(len(casePool), func(i, j int) { casePool[i], casePool[j] = casePool[j], casePool[i] })
	if len(casePool) > 3 {
		casePool = casePool[:3]
	}

	verbPool := make([]curriculum.VerbDrill, 0, len(s.catalog.VerbDrills))
	for _, d := range s.catalog.VerbDrills {
		if d.Level == level {
			verbPool = append(verbPool, d)
		}
	}
	if len(verbPool) < 2 {
		verbPool = append([]curriculum.VerbDrill(nil), s.catalog.VerbDrills...)
	}
	rng.Shuffle(len(verbPool), func(i, j int) { verbPool[i], verbPool[j] = verbPool[j], verbPool[i] })
	if len(verbPool) > 2 {
		verbPool = verbPool[:2]
	}

	questions := make([]examPublicQuestion, 0, len(quizPool)+len(casePool)+len(verbPool))
	for _, q := range quizPool {
		questions = append(questions, examPublicQuestion{
			ID:       q.ID,
			Kind:     "quiz",
			PromptUz: q.PromptUz,
			PromptRu: q.PromptRu,
			Options:  q.Options,
		})
	}
	for _, d := range casePool {
		questions = append(questions, examPublicQuestion{
			ID:       d.ID,
			Kind:     "case",
			PromptUz: d.Uz + " (" + d.Base + ")",
			PromptRu: d.SentenceRu,
			Options:  d.Options,
		})
	}
	for _, d := range verbPool {
		questions = append(questions, examPublicQuestion{
			ID:       d.ID,
			Kind:     "verb",
			PromptUz: d.Uz + " (" + d.Base + ")",
			PromptRu: d.SentenceRu,
			Options:  d.Options,
		})
	}

	passedLevels, _ := s.store.ListPassedExamLevels(r.Context(), user.TelegramID)
	recent, _ := s.store.ListRecentExams(r.Context(), user.TelegramID, 5)
	writeJSON(w, http.StatusOK, map[string]any{
		"level":         level,
		"duration_sec":  examDurationSec,
		"pass_pct":      examPassPct,
		"questions":     questions,
		"passed_levels": passedLevels,
		"recent_exams":  recent,
	})
}

func (s *Server) handleSubmitExam(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Level       string `json:"level"`
		DurationSec int    `json:"duration_sec"`
		Answers     []struct {
			ID            string `json:"id"`
			Kind          string `json:"kind"`
			SelectedIndex int    `json:"selected_index"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 32768); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if len(body.Answers) == 0 || len(body.Answers) > 30 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}
	level := normalizeExamLevel(body.Level, user.Level)
	dur := body.DurationSec
	if dur < 0 {
		dur = 0
	}
	if dur > examDurationSec+60 {
		dur = examDurationSec
	}

	type gradedExamItem struct {
		ID            string `json:"id"`
		Kind          string `json:"kind"`
		Correct       bool   `json:"correct"`
		CorrectIndex  int    `json:"correct_index"`
		ExplanationUz string `json:"explanation_uz"`
	}
	seen := map[string]bool{}
	score := 0
	results := make([]gradedExamItem, 0, len(body.Answers))
	for _, a := range body.Answers {
		key := a.Kind + ":" + a.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		var (
			correctIdx int
			expl       string
			ok         bool
		)
		switch a.Kind {
		case "case":
			if d, found := s.catalog.CaseDrillByID[a.ID]; found {
				correctIdx, expl, ok = d.CorrectIndex, d.ExplanationUz, true
			}
		case "verb":
			if d, found := s.catalog.VerbDrillByID[a.ID]; found {
				correctIdx, expl, ok = d.CorrectIndex, d.ExplanationUz, true
			}
		default:
			a.Kind = "quiz"
			if q, found := s.catalog.QuizByID[a.ID]; found {
				correctIdx, expl, ok = q.CorrectIndex, q.ExplanationUz, true
			}
		}
		if !ok {
			continue
		}
		right := a.SelectedIndex == correctIdx
		if right {
			score++
		}
		results = append(results, gradedExamItem{
			ID:            a.ID,
			Kind:          a.Kind,
			Correct:       right,
			CorrectIndex:  correctIdx,
			ExplanationUz: expl,
		})
	}
	total := len(results)
	if total == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no valid questions"})
		return
	}
	pct := (score * 100) / total
	passed := pct >= examPassPct
	now := time.Now()
	firstPass, xpAwarded, updated, err := s.store.RecordExamAttempt(r.Context(), user.TelegramID, level, score, total, passed, dur, now)
	if err != nil {
		s.serverError(w, r, "failed to record exam", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	writeJSON(w, http.StatusOK, map[string]any{
		"level":      level,
		"score":      score,
		"total":      total,
		"pct":        pct,
		"passed":     passed,
		"first_pass": firstPass,
		"xp_awarded": xpAwarded,
		"results":    results,
		"user":       updated,
	})
}
