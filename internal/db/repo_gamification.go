package db

import (
	"context"
	"fmt"
	"time"
)

// ActivityDay summarizes one Tashkent calendar day for the 14-day activity chart.
type ActivityDay struct {
	Date             string `json:"date"`
	XPEarned         int    `json:"xp_earned"`
	WordsReviewed    int    `json:"words_reviewed"`
	QuizzesCompleted int    `json:"quizzes_completed"`
}

// Achievement represents a learner badge definition and unlock state.
type Achievement struct {
	ID         string `json:"id"`
	Emoji      string `json:"emoji"`
	TitleUz    string `json:"title_uz"`
	DescUz     string `json:"desc_uz"`
	Unlocked   bool   `json:"unlocked"`
	UnlockedAt string `json:"unlocked_at,omitempty"`
}

// WeeklyQuest represents one of the three recurring Monday–Sunday missions.
type WeeklyQuest struct {
	ID          string `json:"id"`
	Emoji       string `json:"emoji"`
	TitleUz     string `json:"title_uz"`
	Progress    int    `json:"progress"`
	Target      int    `json:"target"`
	XPReward    int    `json:"xp_reward"`
	GrantFreeze bool   `json:"grant_freeze"`
	Completed   bool   `json:"completed"`
	Claimed     bool   `json:"claimed"`
}

// GetActivityHistory returns the last `days` Tashkent days (oldest first), zero-filling empty days.
func (s *Store) GetActivityHistory(ctx context.Context, telegramID int64, days int, now time.Time) ([]ActivityDay, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	todayStart := LocalDayStart(now)
	startDate := LocalDateString(todayStart.AddDate(0, 0, -(days - 1)))
	rows, err := s.sql.QueryContext(ctx, `
		SELECT activity_date, xp_earned, words_reviewed, quizzes_completed
		FROM daily_activity
		WHERE telegram_id = ? AND activity_date >= ?
	`, telegramID, startDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byDate := map[string]ActivityDay{}
	for rows.Next() {
		var d ActivityDay
		if err := rows.Scan(&d.Date, &d.XPEarned, &d.WordsReviewed, &d.QuizzesCompleted); err != nil {
			return nil, err
		}
		byDate[d.Date] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]ActivityDay, 0, days)
	for i := days - 1; i >= 0; i-- {
		date := LocalDateString(todayStart.AddDate(0, 0, -i))
		if existing, ok := byDate[date]; ok {
			out = append(out, existing)
		} else {
			out = append(out, ActivityDay{Date: date})
		}
	}
	return out, nil
}

// SyncAndListAchievements evaluates unlock conditions, persists newly unlocked badges, and returns all badges.
func (s *Store) SyncAndListAchievements(ctx context.Context, telegramID int64, totalLessonsByLevel map[string]int, now time.Time) ([]Achievement, []string, error) {
	user, err := s.GetUser(ctx, telegramID)
	if err != nil {
		return nil, nil, err
	}
	completedLessons, _ := s.ListCompletedLessons(ctx, telegramID)
	completedStories, _ := s.ListCompletedStories(ctx, telegramID)
	srsStats, _ := s.GetSRSStats(ctx, telegramID, now)

	var caseCorrect, verbCorrect int
	_ = s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(correct), 0) FROM user_case_items WHERE telegram_id = ?`, telegramID).Scan(&caseCorrect)
	_ = s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(correct), 0) FROM user_verb_items WHERE telegram_id = ?`, telegramID).Scan(&verbCorrect)

	doneSet := map[string]bool{}
	for _, id := range completedLessons {
		doneSet[id] = true
	}
	levelDoneCount := map[string]int{}
	for _, id := range completedLessons {
		if len(id) >= 2 {
			prefix := id[:2]
			levelDoneCount[prefix]++
		}
	}
	completedLevelsMap := map[string]bool{}
	for lvl, total := range totalLessonsByLevel {
		if total <= 0 {
			continue
		}
		prefix := ""
		switch lvl {
		case "A1":
			prefix = "a1"
		case "A2":
			prefix = "a2"
		case "B1":
			prefix = "b1"
		case "B2":
			prefix = "b2"
		}
		if prefix != "" && levelDoneCount[prefix] >= total {
			completedLevelsMap[lvl] = true
		}
	}
	if passedLevels, err := s.ListPassedExamLevels(ctx, telegramID); err == nil {
		for _, lvl := range passedLevels {
			completedLevelsMap[lvl] = true
		}
	}
	completedLevels := make([]string, 0, len(completedLevelsMap))
	for _, lvl := range []string{"A1", "A2", "B1", "B2"} {
		if completedLevelsMap[lvl] {
			completedLevels = append(completedLevels, lvl)
		}
	}

	defs := []struct {
		id, emoji, title, desc string
		earned                 bool
	}{
		{"first_lesson", "📖", "Birinchi qadam", "1-darsni tugatish", len(completedLessons) >= 1},
		{"streak_3", "🔥", "3 kunlik odat", "3 kun ketma-ket shug‘ullanish", user.LongestStreak >= 3},
		{"streak_7", "⚡", "Haftalik chempion", "7 kunlik streak", user.LongestStreak >= 7},
		{"streak_30", "👑", "Temir intizom", "30 kunlik streak", user.LongestStreak >= 30},
		{"vocab_25", "🃏", "So‘z yig‘uvchi", "25 ta so‘z qo‘shish", srsStats.TotalEnrolled >= 25},
		{"vocab_100", "🧠", "So‘z ustasi", "100 ta so‘z qo‘shish", srsStats.TotalEnrolled >= 100},
		{"cases_master", "🧩", "Kelishik bilimdoni", "20 ta to‘g‘ri kelishik javobi", caseCorrect >= 20},
		{"verbs_master", "📚", "Fe’l ustasi", "20 ta to‘g‘ri fe’l javobi", verbCorrect >= 20},
		{"story_reader", "🌙", "Kitobxon", "Kamida 3 ta hikoyani o‘qish", len(completedStories) >= 3},
		{"level_master", "🎓", "Bosqich g‘olibi", "Istalgan daraja darslarini to‘liq tugatish", len(completedLevels) >= 1},
	}

	for _, d := range defs {
		if d.earned {
			_, _ = s.sql.ExecContext(ctx, `INSERT OR IGNORE INTO user_achievements (telegram_id, badge_id) VALUES (?, ?)`, telegramID, d.id)
		}
	}
	rows, err := s.sql.QueryContext(ctx, `SELECT badge_id, unlocked_at FROM user_achievements WHERE telegram_id = ?`, telegramID)
	if err != nil {
		return nil, completedLevels, err
	}
	defer rows.Close()

	unlockedMap := map[string]string{}
	for rows.Next() {
		var id string
		var t time.Time
		if err := rows.Scan(&id, &t); err == nil {
			unlockedMap[id] = LocalDateString(t)
		}
	}
	out := make([]Achievement, 0, len(defs))
	for _, d := range defs {
		at, ok := unlockedMap[d.id]
		out = append(out, Achievement{
			ID:         d.id,
			Emoji:      d.emoji,
			TitleUz:    d.title,
			DescUz:     d.desc,
			Unlocked:   ok,
			UnlockedAt: at,
		})
	}
	return out, completedLevels, nil
}

// GetWeeklyQuests computes current Tashkent week mission progress and claim state.
func (s *Store) GetWeeklyQuests(ctx context.Context, telegramID int64, now time.Time) (string, []WeeklyQuest, error) {
	weekStart := LocalWeekStart(now)
	weekKey := LocalDateString(weekStart)
	weekStartSQL := sqlTimestamp(weekStart)

	var lessonsWeek, storiesWeek, wordsWeek, quizzesWeek int
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_lessons WHERE telegram_id = ? AND completed_at >= ?`, telegramID, weekStartSQL).Scan(&lessonsWeek)
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_stories WHERE telegram_id = ? AND completed_at >= ?`, telegramID, weekStartSQL).Scan(&storiesWeek)
	_ = s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(words_reviewed), 0), COALESCE(SUM(quizzes_completed), 0) FROM daily_activity WHERE telegram_id = ? AND activity_date >= ?`, telegramID, weekKey).Scan(&wordsWeek, &quizzesWeek)

	rows, err := s.sql.QueryContext(ctx, `SELECT quest_id FROM user_weekly_quests WHERE telegram_id = ? AND week_key = ?`, telegramID, weekKey)
	if err != nil {
		return weekKey, nil, err
	}
	defer rows.Close()
	claimed := map[string]bool{}
	for rows.Next() {
		var qid string
		if err := rows.Scan(&qid); err == nil {
			claimed[qid] = true
		}
	}

	lp := lessonsWeek + storiesWeek
	quests := []WeeklyQuest{
		{ID: "q_lessons", Emoji: "📚", TitleUz: "2 ta dars yoki hikoya tugatish", Progress: minInt(lp, 2), Target: 2, XPReward: 40, Completed: lp >= 2, Claimed: claimed["q_lessons"]},
		{ID: "q_words", Emoji: "🃏", TitleUz: "15 ta so‘z kartochkasini takrorlash", Progress: minInt(wordsWeek, 15), Target: 15, XPReward: 40, Completed: wordsWeek >= 15, Claimed: claimed["q_words"]},
		{ID: "q_practice", Emoji: "🎯", TitleUz: "3 ta test yoki mashq bajarish", Progress: minInt(quizzesWeek, 3), Target: 3, XPReward: 50, GrantFreeze: true, Completed: quizzesWeek >= 3, Claimed: claimed["q_practice"]},
	}
	return weekKey, quests, nil
}

// ClaimWeeklyQuest grants XP (and optional streak freeze) for a completed quest exactly once per week.
func (s *Store) ClaimWeeklyQuest(ctx context.Context, telegramID int64, weekKey, questID string, xpReward int, grantFreeze bool, maxFreezes int, now time.Time) (bool, User, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO user_weekly_quests (telegram_id, week_key, quest_id)
		VALUES (?, ?, ?)
	`, telegramID, weekKey, questID)
	if err != nil {
		return false, User{}, fmt.Errorf("claim quest: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		u, uErr := s.GetUser(ctx, telegramID)
		return false, u, uErr
	}
	if err := addXPInTx(ctx, tx, telegramID, xpReward, 0, 0, now); err != nil {
		return false, User{}, err
	}
	if grantFreeze && maxFreezes > 0 {
		_, _ = tx.ExecContext(ctx, `
			UPDATE users SET streak_freezes = CASE WHEN streak_freezes < ? THEN streak_freezes + 1 ELSE streak_freezes END
			WHERE telegram_id = ?
		`, maxFreezes, telegramID)
	}
	if err := tx.Commit(); err != nil {
		return false, User{}, err
	}
	u, err := s.GetUser(ctx, telegramID)
	return true, u, err
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
