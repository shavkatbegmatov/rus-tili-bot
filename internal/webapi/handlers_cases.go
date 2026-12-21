package webapi

import (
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

const webCaseSessionKey = "cases"

type publicCaseDrill struct {
	ID         string   `json:"id"`
	Case       string   `json:"case"`
	Level      string   `json:"level"`
	SentenceRu string   `json:"sentence_ru"`
	Base       string   `json:"base"`
	Options    []string `json:"options"`
	Uz         string   `json:"uz"`
}

func (s *Server) caseTitleUz(mode string) string {
	switch mode {
	case bot.CaseModeMix:
		return "🔀 Aralash mashq"
	case bot.CaseModeReview:
		return "🔁 Xatolar ustida ishlash"
	}
	if gc, ok := s.catalog.CaseByID[mode]; ok {
		return gc.Emoji + " " + gc.NameUz
	}
	return "🧩 Kelishik mashqi"
}

func (s *Server) handleListCases(w http.ResponseWriter, r *http.Request, user db.User) {
	stats, err := s.store.CaseItemStats(r.Context(), user.TelegramID)
	if err != nil {
		s.logger.Warn("case stats failed", "err", err)
		stats = map[string]db.CaseItemStat{}
	}
	sessionsToday, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.CaseAttemptType, time.Now())

	type caseEntry struct {
		curriculum.GrammarCase
		Correct     int `json:"correct"`
		Wrong       int `json:"wrong"`
		Total       int `json:"total"`
		AccuracyPct int `json:"accuracy_pct"`
		DrillCount  int `json:"drill_count"`
	}

	out := make([]caseEntry, 0, len(s.catalog.Cases))
	reviewCount := 0
	for _, gc := range s.catalog.Cases {
		drills := s.catalog.CaseDrillsByCase[gc.ID]
		right, wrong := 0, 0
		for _, d := range drills {
			st := stats[d.ID]
			right += st.Correct
			wrong += st.Wrong
			if st.NeedsReview {
				reviewCount++
			}
		}
		total := right + wrong
		pct := 0
		if total > 0 {
			pct = right * 100 / total
		}
		out = append(out, caseEntry{
			GrammarCase: gc,
			Correct:     right,
			Wrong:       wrong,
			Total:       total,
			AccuracyPct: pct,
			DrillCount:  len(drills),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"cases":                 out,
		"review_count":          reviewCount,
		"sessions_today":        sessionsToday,
		"max_rewarded_sessions": bot.MaxRewardedCaseSessions,
		"session_size":          bot.CaseSessionSize,
		"mix_size":              bot.CaseMixSize,
	})
}

func (s *Server) handleStartCases(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	stats, err := s.store.CaseItemStats(r.Context(), user.TelegramID)
	if err != nil {
		s.logger.Warn("case stats failed", "err", err)
		stats = map[string]db.CaseItemStat{}
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	var ids []string
	switch mode {
	case bot.CaseModeMix:
		ids = bot.PickCaseDrills(s.catalog.CaseDrills, user.Level, stats, bot.CaseMixSize, rng)
	case bot.CaseModeReview:
		due, err := s.store.CaseReviewItems(r.Context(), user.TelegramID, 100)
		if err != nil {
			s.serverError(w, r, "failed to load review items", err)
			return
		}
		for _, id := range due {
			if _, ok := s.catalog.CaseDrillByID[id]; ok && len(ids) < bot.CaseMixSize {
				ids = append(ids, id)
			}
		}
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		if len(ids) == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Takrorlash uchun xato qolmadi"})
			return
		}
	default:
		if _, ok := s.catalog.CaseByID[mode]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown case mode"})
			return
		}
		ids = bot.PickCaseDrills(s.catalog.CaseDrillsByCase[mode], user.Level, stats, bot.CaseSessionSize, rng)
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mashqlar topilmadi"})
		return
	}

	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, webCaseSessionKey, ids); err != nil {
		s.serverError(w, r, "failed to save case session", err)
		return
	}

	drills := make([]publicCaseDrill, 0, len(ids))
	for _, id := range ids {
		d, ok := s.catalog.CaseDrillByID[id]
		if !ok {
			continue
		}
		opts := d.Options
		if opts == nil {
			opts = []string{}
		}
		drills = append(drills, publicCaseDrill{
			ID:         d.ID,
			Case:       d.Case,
			Level:      d.Level,
			SentenceRu: d.SentenceRu,
			Base:       d.Base,
			Options:    opts,
			Uz:         d.Uz,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mode":     mode,
		"title_uz": s.caseTitleUz(mode),
		"drills":   drills,
	})
}

func (s *Server) handleSubmitCases(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Answers []struct {
			DrillID       string `json:"drill_id"`
			SelectedIndex int    `json:"selected_index"`
		} `json:"answers"`
	}
	if err := decodeJSON(w, r, &body, 32768); err != nil || len(body.Answers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}

	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, webCaseSessionKey)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol kelishik mashqi topilmadi. Qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load case session", err)
		return
	}

	selected := make(map[string]int, len(body.Answers))
	for _, a := range body.Answers {
		if _, seen := selected[a.DrillID]; !seen {
			selected[a.DrillID] = a.SelectedIndex
		}
	}

	type gradedDrill struct {
		DrillID       string `json:"drill_id"`
		Correct       bool   `json:"correct"`
		SelectedIndex int    `json:"selected_index"`
		CorrectIndex  int    `json:"correct_index"`
		FilledRu      string `json:"filled_ru"`
		Uz            string `json:"uz"`
		ExplanationUz string `json:"explanation_uz"`
	}

	now := time.Now()
	score := 0
	total := 0
	results := make([]gradedDrill, 0, len(issued))
	itemResults := make([]db.CaseItemResult, 0, len(issued))
	for _, id := range issued {
		d, ok := s.catalog.CaseDrillByID[id]
		if !ok {
			continue
		}
		total++
		sel, answered := selected[id]
		if !answered {
			sel = -1
		}
		isCorrect := answered && sel == d.CorrectIndex
		if isCorrect {
			score++
		}
		itemResults = append(itemResults, db.CaseItemResult{ItemID: d.ID, Correct: isCorrect})
		results = append(results, gradedDrill{
			DrillID:       d.ID,
			Correct:       isCorrect,
			SelectedIndex: sel,
			CorrectIndex:  d.CorrectIndex,
			FilledRu:      d.Filled(d.Answer()),
			Uz:            d.Uz,
			ExplanationUz: d.ExplanationUz,
		})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol kelishik mashqi topilmadi. Qaytadan boshlang."})
		return
	}

	if err := s.store.RecordCaseAnswers(r.Context(), user.TelegramID, itemResults, now); err != nil {
		s.logger.Warn("record case answers failed", "err", err)
	}

	sessionsToday, err := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.CaseAttemptType, now)
	if err != nil {
		s.logger.Warn("count case sessions failed", "err", err)
		sessionsToday = bot.MaxRewardedCaseSessions
	}
	xpEarned := bot.CaseXP(score, sessionsToday)
	updatedUser, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, bot.CaseAttemptType, score, total, xpEarned, now)
	if err != nil {
		s.serverError(w, r, "failed to record case attempt", err)
		return
	}
	updatedUser.StreakDays = updatedUser.CurrentStreak(now)

	xpNote := ""
	if xpEarned == 0 && sessionsToday >= bot.MaxRewardedCaseSessions {
		xpNote = fmt.Sprintf("XP kelishik mashqi uchun kuniga %d martagacha beriladi.", bot.MaxRewardedCaseSessions)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"score":      score,
		"total":      total,
		"xp_awarded": xpEarned,
		"xp_note":    xpNote,
		"results":    results,
		"user":       updatedUser,
	})
}
