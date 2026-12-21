package webapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"rus_tili_bot/internal/ai"
	"rus_tili_bot/internal/bot"
	"rus_tili_bot/internal/curriculum"
	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/srs"
	"rus_tili_bot/internal/telegram"
	"rus_tili_bot/internal/version"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	mode, err := s.store.JournalMode(r.Context())
	if err != nil {
		s.logger.Error("health check failed", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "error", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"sqlite":     mode,
		"ai_enabled": s.gemini.IsEnabled(),
		"dev_mode":   s.devMode,
		"version":    version.Commit,
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version": version.Commit,
	})
}

func (s *Server) handleTelegramWebhook(w http.ResponseWriter, r *http.Request) {
	// No secret means polling mode (config clears it): forged updates must not reach the router.
	if s.webhookSecret == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.webhookSecret)) != 1 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var upd telegram.Update
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid update json"})
		return
	}
	if s.router != nil {
		s.router.Enqueue(upd)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request, user db.User) {
	now := time.Now()
	act, _ := s.store.GetTodayActivity(r.Context(), user.TelegramID, now)
	completed, _ := s.store.ListCompletedLessons(r.Context(), user.TelegramID)
	if completed == nil {
		completed = []string{}
	}
	srsStats, _ := s.store.GetSRSStats(r.Context(), user.TelegramID, now)
	rank, _ := s.store.GetUserRank(r.Context(), user.TelegramID)
	quizMistakes, _ := s.store.CountQuizMistakes(r.Context(), user.TelegramID)

	aiRem := s.aiDailyLimit - act.AIRequests
	if aiRem < 0 {
		aiRem = 0
	}
	// The stored streak only changes on the next activity; show the streak as it stands now.
	freezesAtRisk := user.FreezesAtRisk(now)
	user.StreakDays = user.CurrentStreak(now)

	writeJSON(w, http.StatusOK, map[string]any{
		"user":               user,
		"freezes_at_risk":    freezesAtRisk,
		"streak_freeze_cost": bot.StreakFreezeCost,
		"max_streak_freezes": bot.MaxStreakFreezes,
		"today":              act,
		"completed_lessons":  completed,
		"total_lessons":      len(s.catalog.AllLessons),
		"total_vocab":        len(s.catalog.AllVocab),
		"srs_stats":          srsStats,
		"rank":               rank,
		"quiz_mistake_count": quizMistakes,
		"ai_enabled":         s.gemini.IsEnabled(),
		"ai_daily_limit":     s.aiDailyLimit,
		"ai_remaining":       aiRem,
	})
}

func (s *Server) handleSetLevel(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Level string `json:"level"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	lvl := strings.ToUpper(strings.TrimSpace(body.Level))
	if lvl != "A1" && lvl != "A2" && lvl != "B1" && lvl != "B2" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "level must be A1, A2, B1, or B2"})
		return
	}
	if err := s.store.SetUserLevel(r.Context(), user.TelegramID, lvl, false); err != nil {
		s.serverError(w, r, "failed to update level", err)
		return
	}
	user.Level = lvl
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		ReminderHour *int  `json:"reminder_hour"`
		DailyGoalXP  *int  `json:"daily_goal_xp"`
		VoiceReply   *bool `json:"voice_reply"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.ReminderHour == nil && body.DailyGoalXP == nil && body.VoiceReply == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no settings provided"})
		return
	}
	if body.VoiceReply != nil {
		if err := s.store.SetVoiceReply(r.Context(), user.TelegramID, *body.VoiceReply); err != nil {
			s.serverError(w, r, "failed to update voice reply", err)
			return
		}
		user.VoiceReply = *body.VoiceReply
	}
	if body.ReminderHour != nil {
		h := *body.ReminderHour
		if h != db.ReminderOff && (h < 0 || h > 23) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "reminder_hour must be -1 or 0..23"})
			return
		}
		if err := s.store.SetReminderHour(r.Context(), user.TelegramID, h); err != nil {
			s.serverError(w, r, "failed to update reminder hour", err)
			return
		}
		user.ReminderHour = h
	}
	if body.DailyGoalXP != nil {
		g := *body.DailyGoalXP
		if g < 20 || g > 300 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "daily_goal_xp must be 20..300"})
			return
		}
		if err := s.store.SetDailyGoalXP(r.Context(), user.TelegramID, g); err != nil {
			s.serverError(w, r, "failed to update daily goal", err)
			return
		}
		user.DailyGoalXP = g
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleListLessons(w http.ResponseWriter, r *http.Request, user db.User) {
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	var list []curriculum.Lesson
	if level == "A1" || level == "A2" || level == "B1" || level == "B2" {
		list = s.catalog.LessonsByLevel[level]
	} else {
		list = s.catalog.AllLessons
	}

	completed, _ := s.store.ListCompletedLessons(r.Context(), user.TelegramID)
	if completed == nil {
		completed = []string{}
	}
	done := make(map[string]bool, len(completed))
	for _, id := range completed {
		done[id] = true
	}

	type lessonSummary struct {
		ID        string `json:"id"`
		Level     string `json:"level"`
		Order     int    `json:"order"`
		TitleUz   string `json:"title_uz"`
		TitleRu   string `json:"title_ru"`
		SummaryUz string `json:"summary_uz"`
		XPReward  int    `json:"xp_reward"`
		Completed bool   `json:"completed"`
	}
	out := make([]lessonSummary, 0, len(list))
	for _, l := range list {
		out = append(out, lessonSummary{
			ID:        l.ID,
			Level:     l.Level,
			Order:     l.Order,
			TitleUz:   l.TitleUz,
			TitleRu:   l.TitleRu,
			SummaryUz: l.SummaryUz,
			XPReward:  l.XPReward,
			Completed: done[l.ID],
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"lessons": out})
}

func (s *Server) handleGetLesson(w http.ResponseWriter, r *http.Request, user db.User) {
	id := r.PathValue("id")
	lesson, ok := s.catalog.LessonByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "lesson not found"})
		return
	}
	completed, _ := s.store.ListCompletedLessons(r.Context(), user.TelegramID)
	if completed == nil {
		completed = []string{}
	}
	isDone := false
	for _, cid := range completed {
		if cid == id {
			isDone = true
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"lesson":    lesson,
		"completed": isDone,
	})
}

func (s *Server) handleCompleteLesson(w http.ResponseWriter, r *http.Request, user db.User) {
	id := r.PathValue("id")
	lesson, ok := s.catalog.LessonByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "lesson not found"})
		return
	}
	newly, updatedUser, err := s.store.CompleteLesson(r.Context(), user.TelegramID, lesson.ID, lesson.XPReward, time.Now())
	if err != nil {
		s.serverError(w, r, "failed to save lesson", err)
		return
	}
	xpAwarded := 0
	if newly {
		xpAwarded = lesson.XPReward
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"newly_completed": newly,
		"xp_awarded":      xpAwarded,
		"user":            updatedUser,
	})
}

func (s *Server) handleGetDialogueAudio(w http.ResponseWriter, r *http.Request, _ db.User) {
	id := r.PathValue("id")
	lesson, ok := s.catalog.LessonByID[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "lesson not found"})
		return
	}
	if len(lesson.Dialogue) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "dialog topilmadi"})
		return
	}
	lines := make([]string, 0, len(lesson.Dialogue))
	for _, d := range lesson.Dialogue {
		if strings.TrimSpace(d.Ru) != "" {
			lines = append(lines, d.Ru)
		}
	}
	wav, err := s.tts.GetOrSynthesizeDialogue(r.Context(), "lesson_"+lesson.ID, lines)
	if err != nil {
		if errors.Is(err, ai.ErrDisabled) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "tts disabled"})
			return
		}
		s.logger.Warn("dialogue tts failed", "lesson_id", lesson.ID, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wav)
}

func (s *Server) handleSRSDue(w http.ResponseWriter, r *http.Request, user db.User) {
	now := time.Now()
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = user.Level
	}

	due, err := s.store.GetDueCards(r.Context(), user.TelegramID, now, 20)
	if err != nil {
		s.serverError(w, r, "failed to load due cards", err)
		return
	}
	if len(due) == 0 {
		added, _ := s.store.EnrollWords(r.Context(), user.TelegramID, s.catalog.VocabIDsForLevel(level), 10, now)
		if added > 0 {
			due, _ = s.store.GetDueCards(r.Context(), user.TelegramID, now, 20)
		}
	}

	type dueCardDTO struct {
		Word      curriculum.VocabWord `json:"word"`
		Intervals map[string]string    `json:"intervals"`
	}
	cards := make([]dueCardDTO, 0, len(due))
	for _, c := range due {
		word, isCustom, ok := s.resolveVocabWord(r.Context(), user.TelegramID, c.WordID)
		if !ok {
			continue
		}
		if !isCustom && r.URL.Query().Get("level") != "" && word.Level != level {
			continue
		}
		state := srs.CardState{
			Repetitions:  c.Repetitions,
			IntervalDays: c.IntervalDays,
			EaseFactor:   c.EaseFactor,
			Lapses:       c.Lapses,
			NextReviewAt: c.NextReviewAt,
		}
		cards = append(cards, dueCardDTO{
			Word: word,
			Intervals: map[string]string{
				"1": srs.FormatIntervalUz(srs.RatingAgain, state, now),
				"2": srs.FormatIntervalUz(srs.RatingHard, state, now),
				"3": srs.FormatIntervalUz(srs.RatingGood, state, now),
				"4": srs.FormatIntervalUz(srs.RatingEasy, state, now),
			},
		})
	}
	stats, _ := s.store.GetSRSStats(r.Context(), user.TelegramID, now)
	writeJSON(w, http.StatusOK, map[string]any{
		"cards": cards,
		"stats": stats,
	})
}

func (s *Server) handleSRSEnroll(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Level string `json:"level"`
	}
	_ = decodeJSON(w, r, &body, 4096)
	level := strings.ToUpper(strings.TrimSpace(body.Level))
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = user.Level
	}
	now := time.Now()
	added, err := s.store.EnrollWords(r.Context(), user.TelegramID, s.catalog.VocabIDsForLevel(level), 10, now)
	if err != nil {
		s.serverError(w, r, "enroll failed", err)
		return
	}
	if added == 0 {
		added, _ = s.store.EnrollWords(r.Context(), user.TelegramID, s.catalog.VocabIDsForLevel("ALL"), 10, now)
	}
	stats, _ := s.store.GetSRSStats(r.Context(), user.TelegramID, now)
	writeJSON(w, http.StatusOK, map[string]any{
		"added": added,
		"stats": stats,
	})
}

func (s *Server) handleSRSReview(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		WordID string `json:"word_id"`
		Rating int    `json:"rating"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.Rating < 1 || body.Rating > 4 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "rating must be 1..4"})
		return
	}
	if _, _, ok := s.resolveVocabWord(r.Context(), user.TelegramID, body.WordID); !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "word not found"})
		return
	}

	now := time.Now()
	card, err := s.store.GetSRSCard(r.Context(), user.TelegramID, body.WordID)
	if db.IsNotFound(err) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Bu so‘z kartochkalaringizda yo‘q"})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load card", err)
		return
	}

	next := srs.Review(srs.CardState{
		Repetitions:  card.Repetitions,
		IntervalDays: card.IntervalDays,
		EaseFactor:   card.EaseFactor,
		Lapses:       card.Lapses,
		NextReviewAt: card.NextReviewAt,
	}, body.Rating, now)

	card.Repetitions = next.Repetitions
	card.IntervalDays = next.IntervalDays
	card.EaseFactor = next.EaseFactor
	card.Lapses = next.Lapses
	card.NextReviewAt = next.NextReviewAt

	updatedUser, xpAwarded, err := s.store.SaveSRSCard(r.Context(), card, srs.ReviewXP, now)
	if errors.Is(err, db.ErrCardNotDue) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Bu kartochkani takrorlash vaqti hali kelmagan"})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to save review", err)
		return
	}
	stats, _ := s.store.GetSRSStats(r.Context(), user.TelegramID, now)
	resp := map[string]any{
		"xp_awarded": xpAwarded,
		"user":       updatedUser,
		"stats":      stats,
	}
	if xpAwarded == 0 {
		resp["xp_note"] = srs.NoReviewXPNoteUz
	}
	writeJSON(w, http.StatusOK, resp)
}

type publicQuizQuestion struct {
	ID       string   `json:"id"`
	Level    string   `json:"level"`
	PromptUz string   `json:"prompt_uz"`
	PromptRu string   `json:"prompt_ru"`
	Options  []string `json:"options"`
}

func toPublicQuestions(qs []curriculum.QuizQuestion) []publicQuizQuestion {
	out := make([]publicQuizQuestion, 0, len(qs))
	for _, q := range qs {
		out = append(out, publicQuizQuestion{
			ID:       q.ID,
			Level:    q.Level,
			PromptUz: q.PromptUz,
			PromptRu: q.PromptRu,
			Options:  q.Options,
		})
	}
	return out
}

func questionIDs(qs []curriculum.QuizQuestion) []string {
	ids := make([]string, 0, len(qs))
	for _, q := range qs {
		ids = append(ids, q.ID)
	}
	return ids
}

func (s *Server) handleGetPlacement(w http.ResponseWriter, r *http.Request, user db.User) {
	qs := s.catalog.PlacementQuestions
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, "placement", questionIDs(qs)); err != nil {
		s.serverError(w, r, "failed to start quiz", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"questions": toPublicQuestions(qs),
	})
}

func (s *Server) handleGetDailyQuiz(w http.ResponseWriter, r *http.Request, user db.User) {
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	if level != "A1" && level != "A2" && level != "B1" && level != "B2" {
		level = user.Level
	}
	pool := append([]curriculum.QuizQuestion(nil), s.catalog.QuizzesByLevel[level]...)
	if len(pool) < 5 {
		pool = append([]curriculum.QuizQuestion(nil), s.catalog.AllQuizzes...)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if len(pool) > 5 {
		pool = pool[:5]
	}
	if err := s.store.SaveWebQuizSession(r.Context(), user.TelegramID, "daily", questionIDs(pool)); err != nil {
		s.serverError(w, r, "failed to start quiz", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"level":     level,
		"questions": toPublicQuestions(pool),
	})
}

type quizSubmission struct {
	Answers []struct {
		QuestionID    string `json:"question_id"`
		SelectedIndex int    `json:"selected_index"`
	} `json:"answers"`
}

func (s *Server) handleSubmitPlacement(w http.ResponseWriter, r *http.Request, user db.User) {
	s.gradeQuizSubmission(w, r, user, "placement")
}

func (s *Server) handleSubmitDailyQuiz(w http.ResponseWriter, r *http.Request, user db.User) {
	s.gradeQuizSubmission(w, r, user, "daily")
}

func (s *Server) gradeQuizSubmission(w http.ResponseWriter, r *http.Request, user db.User, quizType string) {
	var sub quizSubmission
	if err := decodeJSON(w, r, &sub, 32768); err != nil || len(sub.Answers) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "answers required"})
		return
	}

	// Grade only the questions the server issued for this quiz; the session is consumed here,
	// so the same quiz cannot be submitted twice.
	issued, err := s.store.TakeWebQuizSession(r.Context(), user.TelegramID, quizType)
	if errors.Is(err, db.ErrNoQuizSession) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol test topilmadi. Testni qaytadan boshlang."})
		return
	}
	if err != nil {
		s.serverError(w, r, "failed to load quiz", err)
		return
	}

	// First answer per question wins; answers to questions outside the session are ignored.
	selected := make(map[string]int, len(sub.Answers))
	for _, a := range sub.Answers {
		if _, seen := selected[a.QuestionID]; !seen {
			selected[a.QuestionID] = a.SelectedIndex
		}
	}

	type gradedItem struct {
		QuestionID    string `json:"question_id"`
		Correct       bool   `json:"correct"`
		SelectedIndex int    `json:"selected_index"`
		CorrectIndex  int    `json:"correct_index"`
		ExplanationUz string `json:"explanation_uz"`
	}

	score := 0
	total := 0
	results := make([]gradedItem, 0, len(issued))
	for _, id := range issued {
		q, ok := s.catalog.QuizByID[id]
		if !ok {
			continue
		}
		total++
		sel, answered := selected[id]
		if !answered {
			sel = -1
		}
		isCorrect := answered && sel == q.CorrectIndex
		if isCorrect {
			score++
		}
		results = append(results, gradedItem{
			QuestionID:    q.ID,
			Correct:       isCorrect,
			SelectedIndex: sel,
			CorrectIndex:  q.CorrectIndex,
			ExplanationUz: q.ExplanationUz,
		})
	}
	if total == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Faol test topilmadi. Testni qaytadan boshlang."})
		return
	}

	now := time.Now()
	mistakeUpdates := make([]db.QuizMistakeResult, 0, len(results))
	for _, item := range results {
		mistakeUpdates = append(mistakeUpdates, db.QuizMistakeResult{QuestionID: item.QuestionID, Correct: item.Correct})
	}
	if err := s.store.RecordQuizMistakes(r.Context(), user.TelegramID, mistakeUpdates, now); err != nil {
		s.logger.Warn("record quiz mistakes failed", "err", err)
	}
	dailyToday, _ := s.store.CountQuizAttemptsToday(r.Context(), user.TelegramID, "daily", now)
	xpEarned := bot.QuizXP(quizType, score, user.PlacementDone, dailyToday)

	updatedUser, err := s.store.RecordQuizAttempt(r.Context(), user.TelegramID, quizType, score, total, xpEarned, now)
	if err != nil {
		s.serverError(w, r, "failed to record quiz", err)
		return
	}

	newLevel := updatedUser.Level
	if quizType == "placement" {
		newLevel = bot.ComputePlacementLevel(score, total)
		_ = s.store.SetUserLevel(r.Context(), user.TelegramID, newLevel, true)
		updatedUser.Level = newLevel
		updatedUser.PlacementDone = true
	}

	xpNote := ""
	if xpEarned == 0 {
		xpNote = bot.QuizNoXPNoteUz
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"quiz_type":  quizType,
		"score":      score,
		"total":      total,
		"xp_awarded": xpEarned,
		"xp_note":    xpNote,
		"new_level":  newLevel,
		"results":    results,
		"user":       updatedUser,
	})
}

// handleLeaderboard returns the all-time leaderboard, or with ?period=week the XP earned in the
// current Tashkent week (Monday to Sunday).
func (s *Server) handleLeaderboard(w http.ResponseWriter, r *http.Request, user db.User) {
	now := time.Now()
	if r.URL.Query().Get("period") == "week" {
		start := db.LocalWeekStart(now)
		next := start.AddDate(0, 0, 7)
		from, to := db.LocalDateString(start), db.LocalDateString(next)
		entries, err := s.store.GetWeeklyLeaderboard(r.Context(), from, to, 20, now)
		if err != nil {
			s.serverError(w, r, "failed to load weekly leaderboard", err)
			return
		}
		me, err := s.store.GetWeeklyRank(r.Context(), user.TelegramID, from, to)
		if err != nil {
			s.serverError(w, r, "failed to load weekly rank", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"period":     "week",
			"entries":    entries,
			"your_rank":  me.Rank,
			"your_xp":    me.XP,
			"week_start": from,
			"week_end":   db.LocalDateString(next.AddDate(0, 0, -1)),
		})
		return
	}

	entries, err := s.store.GetLeaderboard(r.Context(), 20, now)
	if err != nil {
		s.serverError(w, r, "failed to load leaderboard", err)
		return
	}
	rank, _ := s.store.GetUserRank(r.Context(), user.TelegramID)
	writeJSON(w, http.StatusOK, map[string]any{
		"period":    "all",
		"entries":   entries,
		"your_rank": rank,
		"your_xp":   user.XP,
	})
}

// handleBuyStreakFreeze spends XP on one streak freeze. The body carries the freeze count the
// user saw ({"have": n}), so a repeated request buys only once.
func (s *Server) handleBuyStreakFreeze(w http.ResponseWriter, r *http.Request, user db.User) {
	var body struct {
		Have int `json:"have"`
	}
	if err := decodeJSON(w, r, &body, 4096); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	updated, err := s.store.BuyStreakFreeze(r.Context(), user.TelegramID, body.Have, bot.StreakFreezeCost, bot.MaxStreakFreezes)
	if err != nil {
		if notice := bot.BuyStreakFreezeNoticeUz(err); notice != "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": notice})
			return
		}
		s.serverError(w, r, "failed to buy streak freeze", err)
		return
	}
	updated.StreakDays = updated.CurrentStreak(time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleGetAIHistory(w http.ResponseWriter, r *http.Request, user db.User) {
	mode := normalizeAIMode(r.URL.Query().Get("mode"))
	msgs, err := s.store.ListAIMessages(r.Context(), user.TelegramID, mode, 16)
	if err != nil {
		s.serverError(w, r, "failed to load history", err)
		return
	}
	if msgs == nil {
		msgs = []db.AIMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":     mode,
		"messages": msgs,
	})
}

func (s *Server) handleClearAIHistory(w http.ResponseWriter, r *http.Request, user db.User) {
	mode := normalizeAIMode(r.URL.Query().Get("mode"))
	if err := s.store.ClearAIMessages(r.Context(), user.TelegramID, mode); err != nil {
		s.serverError(w, r, "failed to clear history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// aiRequestTimeout bounds a whole AI handler (body read, Gemini call and its retry). It must stay
// below the server's WriteTimeout (60s), otherwise the reply is computed but never delivered.
const aiRequestTimeout = 50 * time.Second

// refundAIRequest gives the quota back after a failed AI call. It runs on a fresh short context
// because the request context may already be cancelled or past its deadline.
func (s *Server) refundAIRequest(parent context.Context, telegramID int64, at time.Time) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := s.store.RefundAIRequest(ctx, telegramID, at); err != nil {
		s.logger.Warn("ai quota refund failed", "err", err)
	}
}

func (s *Server) handleAIChat(w http.ResponseWriter, r *http.Request, user db.User) {
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI Repetitor uchun GEMINI_API_KEY sozlanmagan"})
		return
	}
	var body struct {
		Mode    string `json:"mode"`
		Message string `json:"message"`
	}
	if err := decodeJSON(w, r, &body, 16384); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}
	mode := normalizeAIMode(body.Mode)

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit check failed", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	historyRows, _ := s.store.ListAIMessages(r.Context(), user.TelegramID, mode, 12)
	history := make([]ai.ChatMessage, 0, len(historyRows))
	for _, h := range historyRows {
		history = append(history, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}

	reply, err := s.gemini.Chat(aiCtx, mode, user.Level, history, msg)
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini chat failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}

	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, mode, "user", msg)
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, mode, "model", reply)
	updatedUser, _ := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, 5, 0, 0, time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"reply":        reply,
		"ai_remaining": remaining,
		"xp_awarded":   5,
		"user":         updatedUser,
	})
}

func (s *Server) handleAIChatAudio(w http.ResponseWriter, r *http.Request, user db.User) {
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "AI Repetitor uchun GEMINI_API_KEY sozlanmagan"})
		return
	}
	audioBytes, mimeType, err := readUploadedAudio(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit check failed", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	historyRows, _ := s.store.ListAIMessages(r.Context(), user.TelegramID, "chat", 12)
	history := make([]ai.ChatMessage, 0, len(historyRows))
	for _, h := range historyRows {
		history = append(history, ai.ChatMessage{Role: h.Role, Content: h.Content})
	}
	transcript, reply, err := s.gemini.ChatAudio(aiCtx, "chat", user.Level, history, audioBytes, mimeType)
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini chat audio failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, "chat", "user", transcript)
	_ = s.store.AddAIMessage(r.Context(), user.TelegramID, "chat", "model", reply)
	updatedUser, _ := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, 5, 0, 0, time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"transcript":   transcript,
		"reply":        reply,
		"ai_remaining": remaining,
		"xp_awarded":   5,
		"user":         updatedUser,
	})
}

func readUploadedAudio(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	const maxUpload = 5 * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+64*1024)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		return nil, "", errors.New("audio hajmi 5 MB dan oshmasligi kerak")
	}
	file, header, err := r.FormFile("audio")
	if err != nil {
		return nil, "", errors.New("audio fayl yuborilmadi")
	}
	defer file.Close()
	audioBytes, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
	if err != nil || len(audioBytes) == 0 || len(audioBytes) > maxUpload {
		return nil, "", errors.New("audio fayl noto‘g‘ri")
	}
	mimeType := strings.TrimSpace(r.FormValue("mime_type"))
	if mimeType == "" && header != nil {
		mimeType = header.Header.Get("Content-Type")
	}
	if mimeType == "" {
		mimeType = "audio/wav"
	}
	return audioBytes, mimeType, nil
}

func (s *Server) handleGetDrills(w http.ResponseWriter, r *http.Request, user db.User) {
	level := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	var drills []curriculum.PronunciationDrill
	if level == "A1" || level == "A2" || level == "B1" || level == "B2" {
		drills = s.catalog.DrillsByLevel[level]
	} else {
		drills = s.catalog.PronunciationDrills
	}
	if drills == nil {
		drills = []curriculum.PronunciationDrill{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"drills": drills})
}

func (s *Server) handleEvaluatePronunciation(w http.ResponseWriter, r *http.Request, user db.User) {
	// Started before the upload is read, so slow uploads also count against the deadline.
	aiCtx, cancel := context.WithTimeout(r.Context(), aiRequestTimeout)
	defer cancel()

	if !s.gemini.IsEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Talaffuz tahlili uchun GEMINI_API_KEY sozlanmagan"})
		return
	}
	const maxUpload = 5 * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+64*1024)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "audio hajmi 5 MB dan oshmasligi kerak"})
		return
	}
	file, header, err := r.FormFile("audio")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "audio fayl yuborilmadi"})
		return
	}
	defer file.Close()

	audioBytes, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
	if err != nil || len(audioBytes) == 0 || len(audioBytes) > maxUpload {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "audio fayl noto‘g‘ri"})
		return
	}

	targetPhrase := strings.TrimSpace(r.FormValue("target_phrase"))
	mimeType := strings.TrimSpace(r.FormValue("mime_type"))
	if mimeType == "" && header != nil {
		mimeType = header.Header.Get("Content-Type")
	}
	if mimeType == "" {
		mimeType = "audio/wav"
	}

	chargedAt := time.Now()
	allowed, remaining, err := s.store.CheckAndIncrementAIRateLimit(r.Context(), user.TelegramID, s.aiDailyLimit, chargedAt)
	if err != nil {
		s.serverError(w, r, "rate limit error", err)
		return
	}
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Bugungi AI limitingiz tugadi"})
		return
	}

	eval, err := s.gemini.EvaluatePronunciation(aiCtx, user.Level, targetPhrase, audioBytes, mimeType)
	if err != nil {
		s.refundAIRequest(r.Context(), user.TelegramID, chargedAt)
		s.logger.Warn("gemini pronunciation eval failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}
	updatedUser, _ := s.store.AddXPAndUpdateStreak(r.Context(), user.TelegramID, 15, 0, 0, time.Now())

	writeJSON(w, http.StatusOK, map[string]any{
		"evaluation":   eval,
		"ai_remaining": remaining,
		"xp_awarded":   15,
		"user":         updatedUser,
	})
}

// ttsAllowed limits synthesis to curriculum phrases and the user's own AI tutor replies: both are
// bounded (the replies by the AI daily quota), so arbitrary text cannot run up TTS cost or disk use.
func (s *Server) resolveVocabWord(ctx context.Context, telegramID int64, wordID string) (curriculum.VocabWord, bool, bool) {
	if w, ok := s.catalog.VocabByID[wordID]; ok {
		return w, false, true
	}
	if strings.HasPrefix(wordID, "cw_") {
		cw, err := s.store.GetCustomWord(ctx, telegramID, wordID)
		if err == nil {
			return curriculum.VocabWord{
				ID:        cw.WordID,
				Level:     "Shaxsiy",
				Topic:     "Mening so‘zlarim",
				Ru:        cw.Ru,
				Stress:    cw.Ru,
				Phonetic:  "shaxsiy",
				Uz:        cw.Uz,
				POS:       "so‘z",
				ExampleRu: cw.ExampleRu,
				ExampleUz: cw.ExampleUz,
			}, true, true
		}
	}
	return curriculum.VocabWord{}, false, false
}

func (s *Server) ttsAllowed(ctx context.Context, telegramID int64, text string) bool {
	if s.catalog.IsTTSPhrase(text) {
		return true
	}
	if ok, err := s.store.HasCustomWordText(ctx, telegramID, text); err == nil && ok {
		return true
	}
	ok, err := s.store.HasAIModelReply(ctx, telegramID, text)
	return err == nil && ok
}

func (s *Server) handleTTS(w http.ResponseWriter, r *http.Request, user db.User) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text query param is required"})
		return
	}
	if !s.ttsAllowed(r.Context(), user.TelegramID, text) {
		// The Mini App falls back to the browser's ru-RU voice on any non-200 response.
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error":    "bu matn uchun audio yaratilmaydi",
			"fallback": "speech_synthesis",
		})
		return
	}
	ttsText := text
	if !s.catalog.IsTTSPhrase(text) {
		ttsText = ai.ExtractRussianForTTS(text)
	}
	wav, err := s.tts.GetOrSynthesize(r.Context(), ttsText)
	if err != nil {
		if errors.Is(err, ai.ErrDisabled) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error":    "gemini tts disabled",
				"fallback": "speech_synthesis",
			})
			return
		}
		s.logger.Warn("tts synthesis failed", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": ai.FriendlyErrorUz(err)})
		return
	}

	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(wav)
}

func normalizeAIMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "fix", "translate":
		return strings.ToLower(strings.TrimSpace(m))
	default:
		return "chat"
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
