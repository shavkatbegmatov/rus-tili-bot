package db

import (
	"context"
	"fmt"
	"time"
)

// BotStats holds bot-wide aggregate counts for the admin /stats command. It never carries
// anything that identifies a user.
type BotStats struct {
	Users     int
	NewToday  int
	NewWeek   int // joined in the last 7 Tashkent days, today included
	SeenToday int // opened the bot or the Mini App today

	ActiveToday int // did at least one exercise or AI request
	ActiveWeek  int
	ActiveMonth int
	Streak3     int // users whose live streak is at least 3 days
	Streak7     int

	XPToday, XPWeek                int
	LessonsToday, LessonsWeek      int
	WordsToday, WordsWeek          int
	QuizzesToday, QuizzesWeek      int
	AIToday, AIWeek                int
	AILimitHitToday                int // users who used up today's AI limit
	LevelA1, LevelA2, LevelB1, LevelB2 int
	PlacementDone                      int
	StoriesCompleted                   int
	CustomWordsTotal                   int
	CasesWeek, VerbsWeek               int
	DuelsTotal                         int
	RemindersOn, RemindersOff          int
	BotBlocked, RemindedToday          int
	NextDayCohort, NextDayBack         int // joined 2-31 days ago / studied again the day after joining
	FirstWeekCohort, FirstWeekBack     int // joined 8-37 days ago / studied again within 7 days
}

// activeRow is true for daily_activity rows that record real activity (a refunded AI request
// can leave a row of zeros behind).
const activeRow = `(xp_earned > 0 OR words_reviewed > 0 OR quizzes_completed > 0 OR ai_requests > 0)`

// GetBotStats computes BotStats as of now, in Tashkent days. aiLimit is the daily AI request limit.
func (s *Store) GetBotStats(ctx context.Context, now time.Time, aiLimit int) (BotStats, error) {
	var st BotStats
	dayStart := LocalDayStart(now)
	today := LocalDateString(now)
	yesterday := LocalDateString(dayStart.AddDate(0, 0, -1))
	weekStart := dayStart.AddDate(0, 0, -6)
	week := LocalDateString(weekStart)
	month := LocalDateString(dayStart.AddDate(0, 0, -29))

	err := s.sql.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(created_at >= ?), 0),
		       COALESCE(SUM(created_at >= ?), 0),
		       COALESCE(SUM(updated_at >= ?), 0),
		       COALESCE(SUM(level = 'A1'), 0),
		       COALESCE(SUM(level = 'A2'), 0),
		       COALESCE(SUM(level = 'B1'), 0),
		       COALESCE(SUM(level = 'B2'), 0),
		       COALESCE(SUM(placement_done = 1), 0),
		       COALESCE(SUM(last_active_date >= ? AND streak_days >= 3), 0),
		       COALESCE(SUM(last_active_date >= ? AND streak_days >= 7), 0),
		       COALESCE(SUM(reminder_hour >= 0 AND bot_blocked = 0), 0),
		       COALESCE(SUM(reminder_hour < 0), 0),
		       COALESCE(SUM(bot_blocked = 1), 0),
		       COALESCE(SUM(last_reminder_date = ?), 0)
		FROM users
	`, sqlTimestamp(dayStart), sqlTimestamp(weekStart), sqlTimestamp(dayStart),
		yesterday, yesterday, today).Scan(
		&st.Users, &st.NewToday, &st.NewWeek, &st.SeenToday,
		&st.LevelA1, &st.LevelA2, &st.LevelB1, &st.LevelB2, &st.PlacementDone,
		&st.Streak3, &st.Streak7,
		&st.RemindersOn, &st.RemindersOff, &st.BotBlocked, &st.RemindedToday,
	)
	if err != nil {
		return BotStats{}, fmt.Errorf("user stats: %w", err)
	}

	err = s.sql.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT CASE WHEN activity_date = ? THEN telegram_id END),
		       COUNT(DISTINCT CASE WHEN activity_date >= ? THEN telegram_id END),
		       COUNT(DISTINCT telegram_id),
		       COALESCE(SUM(CASE WHEN activity_date = ? THEN xp_earned END), 0),
		       COALESCE(SUM(CASE WHEN activity_date >= ? THEN xp_earned END), 0),
		       COALESCE(SUM(CASE WHEN activity_date = ? THEN words_reviewed END), 0),
		       COALESCE(SUM(CASE WHEN activity_date >= ? THEN words_reviewed END), 0),
		       COALESCE(SUM(CASE WHEN activity_date = ? THEN quizzes_completed END), 0),
		       COALESCE(SUM(CASE WHEN activity_date >= ? THEN quizzes_completed END), 0),
		       COALESCE(SUM(CASE WHEN activity_date = ? THEN ai_requests END), 0),
		       COALESCE(SUM(CASE WHEN activity_date >= ? THEN ai_requests END), 0),
		       COALESCE(SUM(activity_date = ? AND ai_requests >= ?), 0)
		FROM daily_activity
		WHERE activity_date >= ? AND `+activeRow,
		today, week, today, week, today, week, today, week, today, week, today, aiLimit, month).Scan(
		&st.ActiveToday, &st.ActiveWeek, &st.ActiveMonth,
		&st.XPToday, &st.XPWeek, &st.WordsToday, &st.WordsWeek,
		&st.QuizzesToday, &st.QuizzesWeek, &st.AIToday, &st.AIWeek, &st.AILimitHitToday,
	)
	if err != nil {
		return BotStats{}, fmt.Errorf("activity stats: %w", err)
	}

	err = s.sql.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(completed_at >= ?), 0), COUNT(*)
		FROM user_lessons
		WHERE completed_at >= ?
	`, sqlTimestamp(dayStart), sqlTimestamp(weekStart)).Scan(&st.LessonsToday, &st.LessonsWeek)
	if err != nil {
		return BotStats{}, fmt.Errorf("lesson stats: %w", err)
	}

	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_stories`).Scan(&st.StoriesCompleted)
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_custom_words`).Scan(&st.CustomWordsTotal)
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_case_items WHERE updated_at >= ?`, sqlTimestamp(weekStart)).Scan(&st.CasesWeek)
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_verb_items WHERE updated_at >= ?`, sqlTimestamp(weekStart)).Scan(&st.VerbsWeek)
	_ = s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM quiz_challenges`).Scan(&st.DuelsTotal)

	// Returning learners: of users who joined in a 30-day window, how many studied again on the
	// day after joining, or within the first week. Windows end early enough to be complete.
	st.NextDayCohort, st.NextDayBack, err = s.returnRate(ctx,
		LocalDateString(dayStart.AddDate(0, 0, -31)), LocalDateString(dayStart.AddDate(0, 0, -2)), 1, 1)
	if err != nil {
		return BotStats{}, err
	}
	st.FirstWeekCohort, st.FirstWeekBack, err = s.returnRate(ctx,
		LocalDateString(dayStart.AddDate(0, 0, -37)), LocalDateString(dayStart.AddDate(0, 0, -8)), 1, 7)
	if err != nil {
		return BotStats{}, err
	}
	return st, nil
}

// returnRate counts users who joined between fromDate and toDate (Tashkent dates, inclusive) and
// how many of them were active between firstDay and lastDay days after the day they joined.
func (s *Store) returnRate(ctx context.Context, fromDate, toDate string, firstDay, lastDay int) (cohort, back int, err error) {
	err = s.sql.QueryRowContext(ctx, `
		WITH c AS (SELECT telegram_id, date(created_at, '+5 hours') AS joined FROM users)
		SELECT COUNT(*),
		       COALESCE(SUM(EXISTS (
		           SELECT 1 FROM daily_activity a
		           WHERE a.telegram_id = c.telegram_id
		             AND a.activity_date BETWEEN date(c.joined, ?) AND date(c.joined, ?)
		             AND `+activeRow+`
		       )), 0)
		FROM c
		WHERE c.joined BETWEEN ? AND ?
	`, fmt.Sprintf("+%d days", firstDay), fmt.Sprintf("+%d days", lastDay), fromDate, toDate).Scan(&cohort, &back)
	if err != nil {
		return 0, 0, fmt.Errorf("return rate: %w", err)
	}
	return cohort, back, nil
}
