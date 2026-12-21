package webapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

func (s *Server) handleListStories(w http.ResponseWriter, r *http.Request, user db.User) {
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	var list []curriculum.Story
	if level == "A1" || level == "A2" || level == "B1" || level == "B2" {
		list = s.catalog.StoriesByLevel[level]
	} else {
		list = s.catalog.Stories
	}
	doneIDs, _ := s.store.ListCompletedStories(r.Context(), user.TelegramID)
	done := make(map[string]bool, len(doneIDs))
	for _, id := range doneIDs {
		done[id] = true
	}
	type storySummary struct {
		ID        string `json:"id"`
		Level     string `json:"level"`
		Emoji     string `json:"emoji"`
		TitleRu   string `json:"title_ru"`
		TitleUz   string `json:"title_uz"`
		SummaryUz string `json:"summary_uz"`
		XPReward  int    `json:"xp_reward"`
		Completed bool   `json:"completed"`
	}
	out := make([]storySummary, 0, len(list))
	for _, st := range list {
		out = append(out, storySummary{
			ID:        st.ID,
			Level:     st.Level,
			Emoji:     st.Emoji,
			TitleRu:   st.TitleRu,
			TitleUz:   st.TitleUz,
			SummaryUz: st.SummaryUz,
			XPReward:  st.XPReward,
			Completed: done[st.ID],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"stories": out})
}

func (s *Server) handleGetStory(w http.ResponseWriter, r *http.Request, user db.User) {
	id := r.PathValue("id")
	st, ok := s.catalog.StoryByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "hikoya topilmadi"})
		return
	}
	doneIDs, _ := s.store.ListCompletedStories(r.Context(), user.TelegramID)
	isDone := false
	for _, d := range doneIDs {
		if d == id {
			isDone = true
			break
		}
	}
	type pubQ struct {
		ID       string   `json:"id"`
		PromptUz string   `json:"prompt_uz"`
		Options  []string `json:"options"`
	}
	qs := make([]pubQ, 0, len(st.Questions))
	for _, q := range st.Questions {
		qs = append(qs, pubQ{ID: q.ID, PromptUz: q.PromptUz, Options: q.Options})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"story": map[string]any{
			"id":         st.ID,
			"level":      st.Level,
			"emoji":      st.Emoji,
			"title_ru":   st.TitleRu,
			"title_uz":   st.TitleUz,
			"summary_uz": st.SummaryUz,
			"xp_reward":  st.XPReward,
			"paragraphs": st.Paragraphs,
			"glossary":   st.Glossary,
			"questions":  qs,
		},
		"completed": isDone,
	})
}

func (s *Server) handleGetStoryAudio(w http.ResponseWriter, r *http.Request, _ db.User) {
	id := r.PathValue("id")
	st, ok := s.catalog.StoryByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "hikoya topilmadi"})
		return
	}
	lines := make([]string, 0, len(st.Paragraphs))
	for _, p := range st.Paragraphs {
		if strings.TrimSpace(p.Ru) != "" {
			lines = append(lines, p.Ru)
		}
	}
	wav, err := s.tts.GetOrSynthesizeDialogue(r.Context(), "story_"+st.ID, lines)
	if err != nil {
		if errors.Is(err, ai.ErrDisabled) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "tts disabled"})
			return
		}
		s.logger.Warn("story audio failed", "story_id", st.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wav)
}

func (s *Server) handleSubmitStory(w http.ResponseWriter, r *http.Request, user db.User) {
	id := r.PathValue("id")
	st, ok := s.catalog.StoryByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "hikoya topilmadi"})
		return
	}
	var body struct {
		Answers []struct {
			QuestionID    string `json:"question_id"`
			SelectedIndex int    `json:"selected_index"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 16384); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	selMap := make(map[string]int, len(body.Answers))
	for _, a := range body.Answers {
		if _, seen := selMap[a.QuestionID]; !seen {
			selMap[a.QuestionID] = a.SelectedIndex
		}
	}
	type gradedQ struct {
		QuestionID    string `json:"question_id"`
		Correct       bool   `json:"correct"`
		CorrectIndex  int    `json:"correct_index"`
		ExplanationUz string `json:"explanation_uz"`
	}
	score := 0
	results := make([]gradedQ, 0, len(st.Questions))
	for _, q := range st.Questions {
		sel, answered := selMap[q.ID]
		right := answered && sel == q.CorrectIndex
		if right {
			score++
		}
		results = append(results, gradedQ{
			QuestionID:    q.ID,
			Correct:       right,
			CorrectIndex:  q.CorrectIndex,
			ExplanationUz: q.ExplanationUz,
		})
	}
	newly, updated, err := s.store.CompleteStory(r.Context(), user.TelegramID, st.ID, score, len(st.Questions), st.XPReward, time.Now())
	if err != nil {
		s.serverError(w, r, "failed to save story", err)
		return
	}
	xp := 0
	if newly {
		xp = st.XPReward
	}
	updated.StreakDays = updated.CurrentStreak(time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"score":           score,
		"total":           len(st.Questions),
		"newly_completed": newly,
		"xp_awarded":      xp,
		"results":         results,
		"user":            updated,
	})
}
