package webapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
)

const (
	webListeningSessionKey = "listening"
	webBuilderSessionKey   = "builder"
)

type publicListeningItem struct {
	ID      string   `json:"id"`
	Level   string   `json:"level"`
	Ru      string   `json:"ru"`
	Options []string `json:"options"`
}

func (s *Server) handleGetListening(w http.ResponseWriter, r *http.Request, user db.User) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	items := s.catalog.PickListeningItems(user.Level, bot.PracticeSessionSize, rng)
	if len(items) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []publicListeningItem{}, "sessions_today": 0, "max_rewarded_sessions": bot.MaxRewardedPracticeSessions})
		return
	}
	encoded := make([]string, 0, len(items))
	pub := make([]publicListeningItem, 0, len(items))
	for _, it := range items {
		raw, _ := json.Marshal(it)
		encoded = append(encoded, string(raw))
		pub = append(pub, publicListeningItem{
			ID:      it.ID,
			Level:   it.Level,
			Ru:      it.Ru,
			Options: it.Options,
		})
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, webListeningSessionKey, encoded); err != nil {
		s.serverError(w, r, "failed to save listening session", err)
		return
	}
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.ListenAttemptType, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"items":                 pub,
		"sessions_today":        today,
		"max_rewarded_sessions": bot.MaxRewardedPracticeSessions,
	})
}

func (s *Server) handleSubmitListening(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Answers []struct {
			ID            string `json:"id"`
			SelectedIndex int    `json:"selected_index"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 32768); err != nil || len(body.Answers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}
	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, webListeningSessionKey)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol tinglash mashqi topilmadi. Qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load listening session", err)
		return
	}
	selected := make(map[string]int, len(body.Answers))
	for _, a := range body.Answers {
		if _, seen := selected[a.ID]; !seen {
			selected[a.ID] = a.SelectedIndex
		}
	}

	type graded struct {
		ID            string `json:"id"`
		Correct       bool   `json:"correct"`
		SelectedIndex int    `json:"selected_index"`
		CorrectIndex  int    `json:"correct_index"`
		Ru            string `json:"ru"`
		Stress        string `json:"stress"`
		Uz            string `json:"uz"`
	}
	score, total := 0, 0
	results := make([]graded, 0, len(issued))
	for _, raw := range issued {
		var it curriculum.ListeningItem
		if err := json.Unmarshal([]byte(raw), &it); err != nil {
			continue
		}
		total++
		sel, ok := selected[it.ID]
		if !ok {
			sel = -1
		}
		right := ok && sel == it.CorrectIndex
		if right {
			score++
		}
		results = append(results, graded{
			ID:            it.ID,
			Correct:       right,
			SelectedIndex: sel,
			CorrectIndex:  it.CorrectIndex,
			Ru:            it.Ru,
			Stress:        it.Stress,
			Uz:            it.Uz,
		})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol tinglash mashqi topilmadi."})
		return
	}
	now := time.Now()
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.ListenAttemptType, now)
	xp := bot.PracticeXP(score, today)
	updated, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, bot.ListenAttemptType, score, total, xp, now)
	if err != nil {
		s.serverError(w, r, "failed to record listening attempt", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	xpNote := ""
	if xp == 0 && today >= bot.MaxRewardedPracticeSessions {
		xpNote = fmt.Sprintf("XP tinglash mashqi uchun kuniga %d martagacha beriladi.", bot.MaxRewardedPracticeSessions)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"score":      score,
		"total":      total,
		"xp_awarded": xp,
		"xp_note":    xpNote,
		"results":    results,
		"user":       updated,
	})
}

type publicBuilderItem struct {
	ID     string   `json:"id"`
	Level  string   `json:"level"`
	Uz     string   `json:"uz"`
	Tokens []string `json:"tokens"`
}

func (s *Server) handleGetBuilder(w http.ResponseWriter, r *http.Request, user db.User) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	items := s.catalog.PickBuilderItems(user.Level, bot.PracticeSessionSize, rng)
	ids := make([]string, 0, len(items))
	pub := make([]publicBuilderItem, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
		pub = append(pub, publicBuilderItem{
			ID:     it.ID,
			Level:  it.Level,
			Uz:     it.Uz,
			Tokens: it.Tokens,
		})
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, webBuilderSessionKey, ids); err != nil {
		s.serverError(w, r, "failed to save builder session", err)
		return
	}
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.BuilderAttemptType, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"items":                 pub,
		"sessions_today":        today,
		"max_rewarded_sessions": bot.MaxRewardedPracticeSessions,
	})
}

func (s *Server) handleSubmitBuilder(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Answers []struct {
			ID       string `json:"id"`
			Sentence string `json:"sentence"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 32768); err != nil || len(body.Answers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}
	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, webBuilderSessionKey)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol gap tuzish mashqi topilmadi. Qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load builder session", err)
		return
	}
	given := make(map[string]string, len(body.Answers))
	for _, a := range body.Answers {
		if _, seen := given[a.ID]; !seen {
			given[a.ID] = strings.TrimSpace(a.Sentence)
		}
	}

	type graded struct {
		ID      string `json:"id"`
		Correct bool   `json:"correct"`
		Ru      string `json:"ru"`
		Stress  string `json:"stress"`
		Uz      string `json:"uz"`
		Given   string `json:"given"`
	}
	score, total := 0, 0
	results := make([]graded, 0, len(issued))
	for _, id := range issued {
		it, ok := s.catalog.BuilderByID(id)
		if !ok {
			continue
		}
		total++
		ans := given[id]
		right := curriculum.NormalizeSentence(ans) == curriculum.NormalizeSentence(it.Ru)
		if right {
			score++
		}
		results = append(results, graded{
			ID:      it.ID,
			Correct: right,
			Ru:      it.Ru,
			Stress:  it.Stress,
			Uz:      it.Uz,
			Given:   ans,
		})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol gap tuzish mashqi topilmadi."})
		return
	}
	now := time.Now()
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.BuilderAttemptType, now)
	xp := bot.PracticeXP(score, today)
	updated, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, bot.BuilderAttemptType, score, total, xp, now)
	if err != nil {
		s.serverError(w, r, "failed to record builder attempt", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	xpNote := ""
	if xp == 0 && today >= bot.MaxRewardedPracticeSessions {
		xpNote = fmt.Sprintf("XP gap tuzish mashqi uchun kuniga %d martagacha beriladi.", bot.MaxRewardedPracticeSessions)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"score":      score,
		"total":      total,
		"xp_awarded": xp,
		"xp_note":    xpNote,
		"results":    results,
		"user":       updated,
	})
}

func (s *Server) handleGetQuizMistakes(w http.ResponseWriter, r *http.Request, user db.User) {
	ids, err := s.store.ListQuizMistakes(r.Context(), user.TelegramID, 10)
	if err != nil {
		s.serverError(w, r, "failed to load quiz mistakes", err)
		return
	}
	qs := make([]curriculum.QuizQuestion, 0, len(ids))
	validIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if q, ok := s.catalog.QuizByID[id]; ok {
			qs = append(qs, q)
			validIDs = append(validIDs, id)
		}
	}
	if len(validIDs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"questions": []publicQuizQuestion{}})
		return
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, "mistakes", validIDs); err != nil {
		s.serverError(w, r, "failed to start mistakes quiz", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": toPublicQuestions(qs)})
}

func (s *Server) handleSubmitQuizMistakes(w http.ResponseWriter, r *http.Request, user db.User) {
	s.gradeQuizSubmission(w, r, user, "mistakes")
}

const (
	webDictationSessionKey = "dictation"
	dictationAttemptType   = "dictation"
)

type publicDictationItem struct {
	ID    string `json:"id"`
	Level string `json:"level"`
	Ru    string `json:"ru"`
	Uz    string `json:"uz"`
}

func (s *Server) handleGetDictation(w http.ResponseWriter, r *http.Request, user db.User) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	items := s.catalog.PickDictationItems(user.Level, bot.PracticeSessionSize, rng)
	ids := make([]string, 0, len(items))
	pub := make([]publicDictationItem, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
		pub = append(pub, publicDictationItem{ID: it.ID, Level: it.Level, Ru: it.Ru, Uz: it.Uz})
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, webDictationSessionKey, ids); err != nil {
		s.serverError(w, r, "failed to save dictation session", err)
		return
	}
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, dictationAttemptType, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"items":                 pub,
		"sessions_today":        today,
		"max_rewarded_sessions": bot.MaxRewardedPracticeSessions,
	})
}

func (s *Server) handleSubmitDictation(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Answers []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 32768); err != nil || len(body.Answers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}
	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, webDictationSessionKey)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol imlo mashqi topilmadi. Qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load dictation session", err)
		return
	}
	given := make(map[string]string, len(body.Answers))
	for _, a := range body.Answers {
		if _, seen := given[a.ID]; !seen {
			given[a.ID] = strings.TrimSpace(a.Text)
		}
	}
	type graded struct {
		ID      string `json:"id"`
		Correct bool   `json:"correct"`
		Near    bool   `json:"near"`
		Ru      string `json:"ru"`
		Stress  string `json:"stress"`
		Uz      string `json:"uz"`
		Given   string `json:"given"`
	}
	score, total := 0, 0
	results := make([]graded, 0, len(issued))
	for _, id := range issued {
		it, ok := s.catalog.DictationByID(id)
		if !ok {
			continue
		}
		total++
		ans := given[id]
		okAns, near := curriculum.CheckDictation(ans, it.Ru)
		if okAns {
			score++
		}
		results = append(results, graded{ID: it.ID, Correct: okAns, Near: near, Ru: it.Ru, Stress: it.Stress, Uz: it.Uz, Given: ans})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol imlo mashqi topilmadi."})
		return
	}
	now := time.Now()
	today, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, dictationAttemptType, now)
	xp := bot.PracticeXP(score, today)
	updated, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, dictationAttemptType, score, total, xp, now)
	if err != nil {
		s.serverError(w, r, "failed to record dictation attempt", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	xpNote := ""
	if xp == 0 && today >= bot.MaxRewardedPracticeSessions {
		xpNote = fmt.Sprintf("XP imlo mashqi uchun kuniga %d martagacha beriladi.", bot.MaxRewardedPracticeSessions)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"score":      score,
		"total":      total,
		"xp_awarded": xp,
		"xp_note":    xpNote,
		"results":    results,
		"user":       updated,
	})
}
