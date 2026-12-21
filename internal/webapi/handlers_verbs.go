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

const webVerbSessionKey = "verbs"

type publicVerbDrill struct {
	ID         string   `json:"id"`
	Topic      string   `json:"topic"`
	Level      string   `json:"level"`
	SentenceRu string   `json:"sentence_ru"`
	Base       string   `json:"base"`
	Options    []string `json:"options"`
	Uz         string   `json:"uz"`
}

func (s *Server) verbTitleUz(mode string) string {
	switch mode {
	case bot.VerbModeMix:
		return "🔀 Aralash fe’llar"
	case bot.VerbModeReview:
		return "🔁 Xatolar ustida ishlash"
	}
	if vt, ok := s.catalog.VerbByID[mode]; ok {
		return vt.Emoji + " " + vt.NameUz
	}
	return "📖 Fe’l mashqi"
}

func (s *Server) handleListVerbs(w http.ResponseWriter, r *http.Request, user db.User) {
	stats, err := s.store.VerbItemStats(r.Context(), user.TelegramID)
	if err != nil {
		s.logger.Warn("verb stats failed", "err", err)
		stats = map[string]db.CaseItemStat{}
	}
	sessionsToday, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.VerbAttemptType, time.Now())

	type verbEntry struct {
		curriculum.VerbTopic
		Correct     int `json:"correct"`
		Wrong       int `json:"wrong"`
		Total       int `json:"total"`
		AccuracyPct int `json:"accuracy_pct"`
		DrillCount  int `json:"drill_count"`
	}
	out := make([]verbEntry, 0, len(s.catalog.Verbs))
	reviewCount := 0
	for _, vt := range s.catalog.Verbs {
		drills := s.catalog.VerbDrillsByTopic[vt.ID]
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
		out = append(out, verbEntry{
			VerbTopic:   vt,
			Correct:     right,
			Wrong:       wrong,
			Total:       total,
			AccuracyPct: pct,
			DrillCount:  len(drills),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"topics":                out,
		"review_count":          reviewCount,
		"sessions_today":        sessionsToday,
		"max_rewarded_sessions": bot.MaxRewardedVerbSessions,
		"session_size":          bot.VerbSessionSize,
		"mix_size":              bot.VerbMixSize,
	})
}

func (s *Server) handleStartVerbs(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	stats, _ := s.store.VerbItemStats(r.Context(), user.TelegramID)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	var ids []string
	switch mode {
	case bot.VerbModeMix:
		ids = bot.PickVerbDrills(s.catalog.VerbDrills, user.Level, stats, bot.VerbMixSize, rng)
	case bot.VerbModeReview:
		due, err := s.store.VerbReviewItems(r.Context(), user.TelegramID, 100)
		if err != nil {
			s.serverError(w, r, "failed to load verb review items", err)
			return
		}
		for _, id := range due {
			if _, ok := s.catalog.VerbDrillByID[id]; ok && len(ids) < bot.VerbMixSize {
				ids = append(ids, id)
			}
		}
		rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		if len(ids) == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "Takrorlash uchun xato qolmadi"})
			return
		}
	default:
		if _, ok := s.catalog.VerbByID[mode]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown verb topic"})
			return
		}
		ids = bot.PickVerbDrills(s.catalog.VerbDrillsByTopic[mode], user.Level, stats, bot.VerbSessionSize, rng)
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "mashqlar topilmadi"})
		return
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, webVerbSessionKey, ids); err != nil {
		s.serverError(w, r, "failed to save verb session", err)
		return
	}
	drills := make([]publicVerbDrill, 0, len(ids))
	for _, id := range ids {
		d, ok := s.catalog.VerbDrillByID[id]
		if !ok {
			continue
		}
		opts := d.Options
		if opts == nil {
			opts = []string{}
		}
		drills = append(drills, publicVerbDrill{
			ID:         d.ID,
			Topic:      d.Topic,
			Level:      d.Level,
			SentenceRu: d.SentenceRu,
			Base:       d.Base,
			Options:    opts,
			Uz:         d.Uz,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":     mode,
		"title_uz": s.verbTitleUz(mode),
		"drills":   drills,
	})
}

func (s *Server) handleSubmitVerbs(w http.ResponseWriter, r *http.Request, user db.User) {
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
	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, webVerbSessionKey)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol fe’l mashqi topilmadi. Qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load verb session", err)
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
	score, total := 0, 0
	results := make([]gradedDrill, 0, len(issued))
	itemResults := make([]db.CaseItemResult, 0, len(issued))
	for _, id := range issued {
		d, ok := s.catalog.VerbDrillByID[id]
		if !ok {
			continue
		}
		total++
		sel, answered := selected[id]
		if !answered {
			sel = -1
		}
		right := answered && sel == d.CorrectIndex
		if right {
			score++
		}
		itemResults = append(itemResults, db.CaseItemResult{ItemID: d.ID, Correct: right})
		results = append(results, gradedDrill{
			DrillID:       d.ID,
			Correct:       right,
			SelectedIndex: sel,
			CorrectIndex:  d.CorrectIndex,
			FilledRu:      d.Filled(d.Answer()),
			Uz:            d.Uz,
			ExplanationUz: d.ExplanationUz,
		})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol fe’l mashqi topilmadi."})
		return
	}
	if err := s.store.RecordVerbAnswers(r.Context(), user.TelegramID, itemResults, now); err != nil {
		s.logger.Warn("record verb answers failed", "err", err)
	}
	today, err := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, bot.VerbAttemptType, now)
	if err != nil {
		today = bot.MaxRewardedVerbSessions
	}
	xp := bot.VerbXP(score, today)
	updated, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, bot.VerbAttemptType, score, total, xp, now)
	if err != nil {
		s.serverError(w, r, "failed to record verb attempt", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(now)
	xpNote := ""
	if xp == 0 && today >= bot.MaxRewardedVerbSessions {
		xpNote = fmt.Sprintf("XP fe’l mashqi uchun kuniga %d martagacha beriladi.", bot.MaxRewardedVerbSessions)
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
