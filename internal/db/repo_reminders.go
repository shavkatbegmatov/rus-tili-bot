package db

import (
	"context"
	"fmt"
	"time"
)

// ReminderOff is the reminder_hour value of users who turned daily reminders off.
const ReminderOff = -1

// ReminderCandidate is one user due a daily study reminder, with what the message mentions.
type ReminderCandidate struct {
	TelegramID  int64
	FirstName   string
	StreakDays  int
	LastActive  string
	Freezes     int
	DailyGoalXP int
	XPToday     int
	DueCards    int
}

// ReminderQuery selects who gets a reminder in the current run.
type ReminderQuery struct {
	Now  time.Time
	Hour int // Tashkent hour that is due now
	// ActiveWithin skips users who have not studied (or joined) for longer than this, so people
	// who left are not messaged every day.
	ActiveWithin time.Duration
	// QuietFor skips users who used the bot or the Mini App more recently than this: they are
	// studying right now and need no nudge.
	QuietFor time.Duration
	Limit    int
}

// sqlTimestamp formats t like SQLite's CURRENT_TIMESTAMP (UTC), which created_at and
// updated_at hold, so the columns can be compared as text.
func sqlTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05")
}

// ReminderCandidates returns users whose reminder hour is q.Hour, who have not been reminded
// today, can be reached, have not met today's XP goal, studied or joined within q.ActiveWithin,
// and have been quiet for q.QuietFor.
func (s *Store) ReminderCandidates(ctx context.Context, q ReminderQuery) ([]ReminderCandidate, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	today := LocalDateString(q.Now)
	since := q.Now.Add(-q.ActiveWithin)
	rows, err := s.sql.QueryContext(ctx, `
		SELECT u.telegram_id, u.first_name, u.streak_days, u.last_active_date, u.streak_freezes,
		       CASE WHEN u.daily_goal_xp > 0 THEN u.daily_goal_xp ELSE 50 END,
		       COALESCE(a.xp_earned, 0),
		       (SELECT COUNT(*) FROM user_srs c WHERE c.telegram_id = u.telegram_id AND c.next_review_at <= ?)
		FROM users u
		LEFT JOIN daily_activity a ON a.telegram_id = u.telegram_id AND a.activity_date = ?
		WHERE u.reminder_hour = ?
		  AND u.bot_blocked = 0
		  AND u.last_reminder_date <> ?
		  AND COALESCE(a.xp_earned, 0) < CASE WHEN u.daily_goal_xp > 0 THEN u.daily_goal_xp ELSE 50 END
		  AND (u.last_active_date >= ? OR (u.last_active_date = '' AND u.created_at >= ?))
		  AND u.updated_at <= ?
		ORDER BY u.telegram_id
		LIMIT ?
	`, q.Now.UTC(), today, q.Hour, today,
		LocalDateString(since), sqlTimestamp(since),
		sqlTimestamp(q.Now.Add(-q.QuietFor)), q.Limit)
	if err != nil {
		return nil, fmt.Errorf("reminder candidates: %w", err)
	}
	defer rows.Close()

	var out []ReminderCandidate
	for rows.Next() {
		var c ReminderCandidate
		if err := rows.Scan(&c.TelegramID, &c.FirstName, &c.StreakDays, &c.LastActive, &c.Freezes,
			&c.DailyGoalXP, &c.XPToday, &c.DueCards); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClaimReminder records that the user is being reminded today. It reports false when the user
// was already reminded today, so two bot processes (e.g. during a rolling deploy) never send
// the same reminder twice.
func (s *Store) ClaimReminder(ctx context.Context, telegramID int64, now time.Time) (bool, error) {
	today := LocalDateString(now)
	res, err := s.sql.ExecContext(ctx, `
		UPDATE users SET last_reminder_date = ? WHERE telegram_id = ? AND last_reminder_date <> ?
	`, today, telegramID, today)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetReminderHour sets the Tashkent hour of the user's daily reminder; ReminderOff turns it off.
func (s *Store) SetReminderHour(ctx context.Context, telegramID int64, hour int) error {
	if hour != ReminderOff && (hour < 0 || hour > 23) {
		return fmt.Errorf("reminder hour %d out of range", hour)
	}
	_, err := s.sql.ExecContext(ctx, `
		UPDATE users SET reminder_hour = ?, updated_at = CURRENT_TIMESTAMP WHERE telegram_id = ?
	`, hour, telegramID)
	return err
}

// SetBotBlocked records whether Telegram can deliver messages to the user. It does not touch
// updated_at, which tracks the user's own activity.
func (s *Store) SetBotBlocked(ctx context.Context, telegramID int64, blocked bool) error {
	v := 0
	if blocked {
		v = 1
	}
	_, err := s.sql.ExecContext(ctx, `UPDATE users SET bot_blocked = ? WHERE telegram_id = ?`, v, telegramID)
	return err
}

// WeeklyDigestCandidate holds one active learner's weekly summary for the Sunday digest message.
type WeeklyDigestCandidate struct {
	TelegramID  int64
	FirstName   string
	StreakDays  int
	XPWeek      int
	LessonsWeek int
	WordsWeek   int
	QuizzesWeek int
	WeakTopic   string
}

// WeeklyDigestCandidates returns reachable active learners who have not yet received a digest for weekKey.
func (s *Store) WeeklyDigestCandidates(ctx context.Context, weekKey string, now time.Time, limit int) ([]WeeklyDigestCandidate, error) {
	if limit <= 0 {
		limit = 100
	}
	weekStartSQL := sqlTimestamp(LocalWeekStart(now))
	rows, err := s.sql.QueryContext(ctx, `
		SELECT u.telegram_id, u.first_name, u.streak_days,
		       COALESCE((SELECT SUM(xp_earned) FROM daily_activity a WHERE a.telegram_id = u.telegram_id AND a.activity_date >= ?), 0),
		       (SELECT COUNT(*) FROM user_lessons l WHERE l.telegram_id = u.telegram_id AND l.completed_at >= ?) +
		         (SELECT COUNT(*) FROM user_stories st WHERE st.telegram_id = u.telegram_id AND st.completed_at >= ?),
		       COALESCE((SELECT SUM(words_reviewed) FROM daily_activity a WHERE a.telegram_id = u.telegram_id AND a.activity_date >= ?), 0),
		       COALESCE((SELECT SUM(quizzes_completed) FROM daily_activity a WHERE a.telegram_id = u.telegram_id AND a.activity_date >= ?), 0),
		       CASE
		           WHEN EXISTS (SELECT 1 FROM user_case_items ci WHERE ci.telegram_id = u.telegram_id AND ci.needs_review = 1) THEN 'Kelishiklar'
		           WHEN EXISTS (SELECT 1 FROM user_verb_items vi WHERE vi.telegram_id = u.telegram_id AND vi.needs_review = 1) THEN 'Fe’llar'
		           ELSE ''
		       END
		FROM users u
		WHERE u.bot_blocked = 0
		  AND u.reminder_hour >= 0
		  AND u.last_digest_week <> ?
		  AND u.last_active_date >= ?
		ORDER BY u.telegram_id
		LIMIT ?
	`, weekKey, weekStartSQL, weekStartSQL, weekKey, weekKey, weekKey, weekKey, limit)
	if err != nil {
		return nil, fmt.Errorf("weekly digest candidates: %w", err)
	}
	defer rows.Close()

	var out []WeeklyDigestCandidate
	for rows.Next() {
		var c WeeklyDigestCandidate
		if err := rows.Scan(&c.TelegramID, &c.FirstName, &c.StreakDays,
			&c.XPWeek, &c.LessonsWeek, &c.WordsWeek, &c.QuizzesWeek, &c.WeakTopic); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClaimWeeklyDigest marks weekKey as sent atomically so duplicate digests are never sent.
func (s *Store) ClaimWeeklyDigest(ctx context.Context, telegramID int64, weekKey string) (bool, error) {
	res, err := s.sql.ExecContext(ctx, `
		UPDATE users SET last_digest_week = ? WHERE telegram_id = ? AND last_digest_week <> ?
	`, weekKey, telegramID, weekKey)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// CountBroadcastRecipients returns how many users can currently receive messages from the bot.
func (s *Store) CountBroadcastRecipients(ctx context.Context) (int, error) {
	var n int
	err := s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE bot_blocked = 0`).Scan(&n)
	return n, err
}

// ListBroadcastRecipients returns a page of reachable telegram IDs ordered deterministically.
func (s *Store) ListBroadcastRecipients(ctx context.Context, limit, offset int) ([]int64, error) {
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT telegram_id FROM users WHERE bot_blocked = 0 ORDER BY telegram_id LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
