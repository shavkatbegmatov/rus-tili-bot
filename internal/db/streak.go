package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// missedDays is how many whole Tashkent days passed without activity between lastActive
// (YYYY-MM-DD) and now's day: 0 if the user was active yesterday, -1 if active today, never
// active, or the date is unreadable or in the future.
func missedDays(lastActive string, now time.Time) int {
	last, err := time.ParseInLocation("2006-01-02", lastActive, TashkentTZ)
	if err != nil {
		return -1
	}
	days := int(LocalDayStart(now).Sub(last).Hours()/24 + 0.5)
	if days < 1 {
		return -1
	}
	return days - 1
}

// CurrentStreak is the streak to show at now: the stored streak while it is still alive (the user
// was active today or yesterday, or freezes cover every day missed since), otherwise 0. The stored
// value only changes when the user is next active, so displays should use this.
func CurrentStreak(streak int, lastActive string, freezes int, now time.Time) int {
	if lastActive == LocalDateString(now) {
		return streak
	}
	if missed := missedDays(lastActive, now); missed >= 0 && missed <= freezes {
		return streak
	}
	return 0
}

// CurrentStreak is the user's streak as it stands at now (see the CurrentStreak function).
func (u User) CurrentStreak(now time.Time) int {
	return CurrentStreak(u.StreakDays, u.LastActive, u.StreakFreezes, now)
}

// FreezesAtRisk reports how many freezes will be spent if the user is active today: one for each
// day missed since they were last active (0 when nothing is missed or the streak is already lost).
func (u User) FreezesAtRisk(now time.Time) int {
	missed := missedDays(u.LastActive, now)
	if missed <= 0 || u.StreakDays == 0 || missed > u.StreakFreezes {
		return 0
	}
	return missed
}

var (
	// ErrFreezeLimit means the user already holds the most freezes allowed.
	ErrFreezeLimit = errors.New("streak freeze limit reached")
	// ErrNotEnoughXP means the user cannot pay for a streak freeze.
	ErrNotEnoughXP = errors.New("not enough xp")
	// ErrFreezeChanged means the freeze count changed since the user saw it (e.g. a double tap).
	ErrFreezeChanged = errors.New("streak freezes changed")
)

// BuyStreakFreeze spends cost XP on one streak freeze. have is the count the user saw when
// deciding to buy; the purchase only happens while it still matches, so a double tap buys once.
// The XP leaves the user's total only: XP already earned this week still counts for the weekly
// leaderboard and today's goal.
func (s *Store) BuyStreakFreeze(ctx context.Context, telegramID int64, have, cost, maxFreezes int) (User, error) {
	res, err := s.sql.ExecContext(ctx, `
		UPDATE users
		SET xp = xp - ?, streak_freezes = streak_freezes + 1, updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ? AND streak_freezes = ? AND streak_freezes < ? AND xp >= ?
	`, cost, telegramID, have, maxFreezes, cost)
	if err != nil {
		return User{}, fmt.Errorf("buy streak freeze: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return User{}, err
	}
	u, err := s.GetUser(ctx, telegramID)
	if err != nil {
		return User{}, err
	}
	if n > 0 {
		return u, nil
	}
	switch {
	case u.StreakFreezes != have:
		return u, ErrFreezeChanged
	case u.StreakFreezes >= maxFreezes:
		return u, ErrFreezeLimit
	default:
		return u, ErrNotEnoughXP
	}
}

// LocalWeekStart returns midnight of the Monday that starts now's Tashkent week.
func LocalWeekStart(now time.Time) time.Time {
	day := LocalDayStart(now)
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// WeeklyRank is a user's place on the weekly leaderboard.
type WeeklyRank struct {
	Rank int // 1-based; 0 when the user earned no XP in the week
	XP   int
}

// GetWeeklyLeaderboard returns the users who earned the most XP from the Tashkent date from
// (inclusive) to the date to (exclusive), top first; LeaderboardEntry.XP is the XP of that week.
// StreakDays is each user's current streak at now.
func (s *Store) GetWeeklyLeaderboard(ctx context.Context, from, to string, limit int, now time.Time) ([]LeaderboardEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT u.telegram_id, u.username, u.first_name, u.level, w.xp,
		       u.streak_days, u.last_active_date, u.streak_freezes
		FROM (
			SELECT telegram_id, SUM(xp_earned) AS xp
			FROM daily_activity
			WHERE activity_date >= ? AND activity_date < ?
			GROUP BY telegram_id
		) w
		JOIN users u ON u.telegram_id = w.telegram_id
		WHERE w.xp > 0
		ORDER BY w.xp DESC, u.telegram_id ASC
		LIMIT ?
	`, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("weekly leaderboard: %w", err)
	}
	return scanLeaderboard(rows, now)
}

// GetWeeklyRank returns the user's weekly XP and place between from and to (see GetWeeklyLeaderboard).
func (s *Store) GetWeeklyRank(ctx context.Context, telegramID int64, from, to string) (WeeklyRank, error) {
	var wr WeeklyRank
	err := s.sql.QueryRowContext(ctx, `
		WITH w AS (
			SELECT telegram_id, SUM(xp_earned) AS xp
			FROM daily_activity
			WHERE activity_date >= ? AND activity_date < ?
			GROUP BY telegram_id
		),
		me AS (SELECT COALESCE((SELECT xp FROM w WHERE telegram_id = ?), 0) AS xp)
		SELECT me.xp, 1 + (SELECT COUNT(*) FROM w WHERE w.xp > me.xp) FROM me
	`, from, to, telegramID).Scan(&wr.XP, &wr.Rank)
	if err != nil {
		return WeeklyRank{}, fmt.Errorf("weekly rank: %w", err)
	}
	if wr.XP <= 0 {
		wr = WeeklyRank{}
	}
	return wr, nil
}

func scanLeaderboard(rows *sql.Rows, now time.Time) ([]LeaderboardEntry, error) {
	defer rows.Close()
	out := make([]LeaderboardEntry, 0)
	for rows.Next() {
		var e LeaderboardEntry
		var lastActive string
		var freezes int
		if err := rows.Scan(&e.TelegramID, &e.Username, &e.FirstName, &e.Level, &e.XP,
			&e.StreakDays, &lastActive, &freezes); err != nil {
			return nil, err
		}
		e.StreakDays = CurrentStreak(e.StreakDays, lastActive, freezes, now)
		e.Rank = len(out) + 1
		out = append(out, e)
	}
	return out, rows.Err()
}
