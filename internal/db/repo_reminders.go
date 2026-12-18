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
