package webapi

import (
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

const duelXPPerCorrect = 8

type duelPublicQuestion struct {
	ID       string   `json:"id"`
	Level    string   `json:"level"`
	PromptUz string   `json:"prompt_uz"`
	PromptRu string   `json:"prompt_ru"`
	Options  []string `json:"options"`
}

func (s *Server) duelShareURL(code string) string {
	if s.router == nil {
		return ""
	}
	uname := s.router.BotUsername()
	if uname == "" {
		return ""
	}
	return fmt.Sprintf("https://t.me/%s?start=duel_%s", uname, code)
}

func (s *Server) duelPublicQuestions(ids []string) []duelPublicQuestion {
	out := make([]duelPublicQuestion, 0, len(ids))
	for _, id := range ids {
		q, ok := s.catalog.QuizByID[id]
		if !ok {
			continue
		}
		out = append(out, duelPublicQuestion{
			ID:       q.ID,
			Level:    q.Level,
			PromptUz: q.PromptUz,
			PromptRu: q.PromptRu,
			Options:  q.Options,
		})
	}
	return out
}

func (s *Server) handleCreateDuel(w http.ResponseWriter, r *http.Request, user db.User) {
	pool := append([]curriculum.QuizQuestion(nil), s.catalog.QuizzesByLevel[user.Level]...)
	if len(pool) < 5 {
		pool = append([]curriculum.QuizQuestion(nil), s.catalog.AllQuizzes...)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if len(pool) > 5 {
		pool = pool[:5]
	}
	qIDs := make([]string, 0, len(pool))
	for _, q := range pool {
		qIDs = append(qIDs, q.ID)
	}
	duel, err := s.store.CreateDuel(r.Context(), user.TelegramID, user.Level, qIDs)
	if err != nil {
		s.serverError(w, r, "failed to create duel", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":      duel.Code,
		"level":     duel.Level,
		"share_url": s.duelShareURL(duel.Code),
		"questions": s.duelPublicQuestions(duel.QuestionIDs),
		"entries":   []db.DuelEntry{},
		"submitted": false,
	})
}

func (s *Server) handleGetDuel(w http.ResponseWriter, r *http.Request, user db.User) {
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	duel, err := s.store.GetDuel(r.Context(), code)
	if errors.Is(err, db.ErrDuelNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bellashuv topilmadi"})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load duel", err)
		return
	}
	entries, err := s.store.ListDuelEntries(r.Context(), duel.Code)
	if err != nil {
		s.serverError(w, r, "failed to load duel entries", err)
		return
	}
	submitted := false
	for _, e := range entries {
		if e.TelegramID == user.TelegramID {
			submitted = true
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":      duel.Code,
		"level":     duel.Level,
		"share_url": s.duelShareURL(duel.Code),
		"questions": s.duelPublicQuestions(duel.QuestionIDs),
		"entries":   entries,
		"submitted": submitted,
	})
}

func (s *Server) handleSubmitDuel(w http.ResponseWriter, r *http.Request, user db.User) {
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	duel, err := s.store.GetDuel(r.Context(), code)
	if errors.Is(err, db.ErrDuelNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "bellashuv topilmadi"})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load duel", err)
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
	score := 0
	for _, qID := range duel.QuestionIDs {
		q, ok := s.catalog.QuizByID[qID]
		if !ok {
			continue
		}
		if sel, answered := selMap[qID]; answered && sel == q.CorrectIndex {
			score++
		}
	}
	xpReward := score * duelXPPerCorrect
	now := time.Now()
	recorded, updated, err := s.store.RecordDuelEntry(
		r.Context(), duel.Code, user.TelegramID, user.FirstName, score, len(duel.QuestionIDs), xpReward, now,
	)
	if err != nil {
		s.serverError(w, r, "failed to record duel entry", err)
		return
	}
	entries, _ := s.store.ListDuelEntries(r.Context(), duel.Code)
	awarded := 0
	if recorded {
		awarded = xpReward
	}
	updated.StreakDays = updated.CurrentStreak(now)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":       duel.Code,
		"score":      score,
		"total":      len(duel.QuestionIDs),
		"recorded":   recorded,
		"xp_awarded": awarded,
		"share_url":  s.duelShareURL(duel.Code),
		"entries":    entries,
		"user":       updated,
	})
}
