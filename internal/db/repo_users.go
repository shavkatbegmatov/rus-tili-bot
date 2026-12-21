package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// User represents a learner profile stored in SQLite.
type User struct {
	TelegramID    int64  `json:"telegram_id"`
	Username      string `json:"username"`
	FirstName     string `json:"first_name"`
	Level         string `json:"level"`
	XP            int    `json:"xp"`
	StreakDays    int    `json:"streak_days"`
	LongestStreak int    `json:"longest_streak"`
	LastActive    string `json:"last_active_date"`
	DailyGoalXP   int    `json:"daily_goal_xp"`
	AIMode        string `json:"ai_mode"`
	PlacementDone bool   `json:"placement_done"`
	// ReminderHour is the Tashkent hour (0-23) of the daily study reminder, or -1 when it is off.
	ReminderHour int `json:"reminder_hour"`
	// StreakFreezes is how many streak freezes the user holds; FreezeUsedDate is the last missed
	// Tashkent day (YYYY-MM-DD) a freeze covered, or "".
	StreakFreezes  int    `json:"streak_freezes"`
	FreezeUsedDate string `json:"freeze_used_date"`
	// VoiceReply enables automatic TTS audio replies after voice messages.
	VoiceReply       bool   `json:"voice_reply"`
	LastDigestWeek   string `json:"-"`
	ReferredBy       int64  `json:"-"`
	ReferralRewarded bool   `json:"-"`
	// BotBlocked is set when Telegram refused to deliver a reminder (the user blocked the bot).
	BotBlocked bool      `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// DailyActivity summarizes one day's learning metrics for a user.
type DailyActivity struct {
	Date             string `json:"date"`
	XPEarned         int    `json:"xp_earned"`
	WordsReviewed    int    `json:"words_reviewed"`
	QuizzesCompleted int    `json:"quizzes_completed"`
	AIRequests       int    `json:"ai_requests"`
}

// LeaderboardEntry represents one row on the XP leaderboard. The leaderboard is shown to every
// user, so the Telegram ID and @username stay server-side (the bot uses the ID to mark "you").
type LeaderboardEntry struct {
	TelegramID int64  `json:"-"`
	Username   string `json:"-"`
	FirstName  string `json:"first_name"`
	Level      string `json:"level"`
	XP         int    `json:"xp"`
	StreakDays int    `json:"streak_days"`
	Rank       int    `json:"rank"`
}

// UpsertUser creates a new user if missing or refreshes username/first_name, then returns the full profile.
func (s *Store) UpsertUser(ctx context.Context, telegramID int64, username, firstName string) (User, error) {
	if firstName == "" && username != "" {
		firstName = username
	}
	if firstName == "" {
		firstName = "O'quvchi"
	}
	_, err := s.sql.ExecContext(ctx, `
		INSERT INTO users (telegram_id, username, first_name)
		VALUES (?, ?, ?)
		ON CONFLICT(telegram_id) DO UPDATE SET
			username = excluded.username,
			first_name = excluded.first_name,
			updated_at = CURRENT_TIMESTAMP
	`, telegramID, username, firstName)
	if err != nil {
		return User{}, fmt.Errorf("upsert user: %w", err)
	}
	return s.GetUser(ctx, telegramID)
}

// GetUser fetches a user by telegram_id.
func (s *Store) GetUser(ctx context.Context, telegramID int64) (User, error) {
	var u User
	var placementInt, blockedInt, voiceInt, refRewardedInt int
	err := s.sql.QueryRowContext(ctx, `
		SELECT telegram_id, username, first_name, level, xp, streak_days, longest_streak,
		       last_active_date, daily_goal_xp, ai_mode, placement_done, reminder_hour, bot_blocked,
		       streak_freezes, freeze_used_date, voice_reply, last_digest_week, referred_by, referral_rewarded,
		       created_at, updated_at
		FROM users
		WHERE telegram_id = ?
	`, telegramID).Scan(
		&u.TelegramID, &u.Username, &u.FirstName, &u.Level, &u.XP,
		&u.StreakDays, &u.LongestStreak, &u.LastActive, &u.DailyGoalXP,
		&u.AIMode, &placementInt, &u.ReminderHour, &blockedInt, &u.StreakFreezes, &u.FreezeUsedDate,
		&voiceInt, &u.LastDigestWeek, &u.ReferredBy, &refRewardedInt,
		&u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return User{}, err
	}
	u.PlacementDone = placementInt == 1
	u.BotBlocked = blockedInt == 1
	u.VoiceReply = voiceInt == 1
	u.ReferralRewarded = refRewardedInt == 1
	return u, nil
}

// SetUserLevel updates the user's active study level (A1, A2, or B1) and optionally marks placement done.
func (s *Store) SetUserLevel(ctx context.Context, telegramID int64, level string, placementDone bool) error {
	p := 0
	if placementDone {
		p = 1
	}
	_, err := s.sql.ExecContext(ctx, `
		UPDATE users
		SET level = ?,
		    placement_done = CASE WHEN ? = 1 THEN 1 ELSE placement_done END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ?
	`, level, p, telegramID)
	return err
}

// SetAIMode stores the user's active AI mode in Telegram chat ("", "chat", "fix", "translate", "pronounce",
// or a role-play id such as "rp_cafe").
func (s *Store) SetAIMode(ctx context.Context, telegramID int64, mode string) error {
	_, err := s.sql.ExecContext(ctx, `
		UPDATE users SET ai_mode = ?, updated_at = CURRENT_TIMESTAMP WHERE telegram_id = ?
	`, mode, telegramID)
	return err
}

// SetDailyGoalXP sets the user's daily XP goal (between 20 and 300).
func (s *Store) SetDailyGoalXP(ctx context.Context, telegramID int64, goal int) error {
	if goal < 20 || goal > 300 {
		return fmt.Errorf("daily goal %d out of range", goal)
	}
	_, err := s.sql.ExecContext(ctx, `
		UPDATE users SET daily_goal_xp = ?, updated_at = CURRENT_TIMESTAMP WHERE telegram_id = ?
	`, goal, telegramID)
	return err
}

// SetVoiceReply toggles automatic voice-to-voice replies for the user.
func (s *Store) SetVoiceReply(ctx context.Context, telegramID int64, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	_, err := s.sql.ExecContext(ctx, `
		UPDATE users SET voice_reply = ?, updated_at = CURRENT_TIMESTAMP WHERE telegram_id = ?
	`, v, telegramID)
	return err
}

// AddXPAndUpdateStreak adds XP, updates Tashkent-local streak, and updates daily_activity atomically.
func (s *Store) AddXPAndUpdateStreak(ctx context.Context, telegramID int64, xpDelta, wordsDelta, quizzesDelta int, now time.Time) (User, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := addXPInTx(ctx, tx, telegramID, xpDelta, wordsDelta, quizzesDelta, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.GetUser(ctx, telegramID)
}

func addXPInTx(ctx context.Context, tx *sql.Tx, telegramID int64, xpDelta, wordsDelta, quizzesDelta int, now time.Time) error {
	var streak, longest, freezes int
	var lastActive, freezeUsed string
	err := tx.QueryRowContext(ctx, `
		SELECT streak_days, longest_streak, last_active_date, streak_freezes, freeze_used_date
		FROM users WHERE telegram_id = ?
	`, telegramID).Scan(&streak, &longest, &lastActive, &freezes, &freezeUsed)
	if err != nil {
		return fmt.Errorf("select user for xp update: %w", err)
	}

	today := LocalDateString(now)

	if xpDelta > 0 || wordsDelta > 0 || quizzesDelta > 0 {
		switch missed := missedDays(lastActive, now); {
		case lastActive == today:
			if streak == 0 {
				streak = 1
			}
		case missed == 0:
			streak++
		case missed > 0 && streak > 0 && missed <= freezes:
			// Freezes cover every missed day: spend one per day and continue the streak.
			freezes -= missed
			freezeUsed = LocalDateString(LocalDayStart(now).AddDate(0, 0, -1))
			streak++
		default:
			streak = 1
		}
		if streak > longest {
			longest = streak
		}
		lastActive = today
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE users
		SET xp = xp + ?,
		    streak_days = ?,
		    longest_streak = ?,
		    last_active_date = ?,
		    streak_freezes = ?,
		    freeze_used_date = ?,
		    updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ?
	`, xpDelta, streak, longest, lastActive, freezes, freezeUsed, telegramID); err != nil {
		return fmt.Errorf("update user xp/streak: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO daily_activity (telegram_id, activity_date, xp_earned, words_reviewed, quizzes_completed)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(telegram_id, activity_date) DO UPDATE SET
			xp_earned = daily_activity.xp_earned + excluded.xp_earned,
			words_reviewed = daily_activity.words_reviewed + excluded.words_reviewed,
			quizzes_completed = daily_activity.quizzes_completed + excluded.quizzes_completed
	`, telegramID, today, xpDelta, wordsDelta, quizzesDelta); err != nil {
		return fmt.Errorf("upsert daily_activity: %w", err)
	}

	// Award referral bonus once inside the same transaction without recursing into addXPInTx.
	if xpDelta > 0 {
		var refBy int64
		var refRewarded int
		if err := tx.QueryRowContext(ctx, `
			SELECT referred_by, referral_rewarded FROM users WHERE telegram_id = ?
		`, telegramID).Scan(&refBy, &refRewarded); err == nil && refBy > 0 && refRewarded == 0 {
			res, uErr := tx.ExecContext(ctx, `
				UPDATE users SET referral_rewarded = 1 WHERE telegram_id = ? AND referral_rewarded = 0
			`, telegramID)
			if uErr == nil {
				if n, _ := res.RowsAffected(); n > 0 {
					for _, bonusID := range []int64{telegramID, refBy} {
						if _, err := tx.ExecContext(ctx, `UPDATE users SET xp = xp + ? WHERE telegram_id = ?`, ReferralBonusXP, bonusID); err != nil {
							return fmt.Errorf("referral bonus xp: %w", err)
						}
						if _, err := tx.ExecContext(ctx, `
							INSERT INTO daily_activity (telegram_id, activity_date, xp_earned)
							VALUES (?, ?, ?)
							ON CONFLICT(telegram_id, activity_date) DO UPDATE SET
								xp_earned = daily_activity.xp_earned + excluded.xp_earned
						`, bonusID, today, ReferralBonusXP); err != nil {
							return fmt.Errorf("referral bonus activity: %w", err)
						}
					}
				}
			}
		}
	}

	return nil
}

// GetTodayActivity returns the user's activity for today in Tashkent time.
func (s *Store) GetTodayActivity(ctx context.Context, telegramID int64, now time.Time) (DailyActivity, error) {
	today := LocalDateString(now)
	act := DailyActivity{Date: today}
	err := s.sql.QueryRowContext(ctx, `
		SELECT xp_earned, words_reviewed, quizzes_completed, ai_requests
		FROM daily_activity
		WHERE telegram_id = ? AND activity_date = ?
	`, telegramID, today).Scan(&act.XPEarned, &act.WordsReviewed, &act.QuizzesCompleted, &act.AIRequests)
	if errors.Is(err, sql.ErrNoRows) {
		return act, nil
	}
	return act, err
}

// GetLeaderboard returns top users ordered by total XP descending; StreakDays is each user's
// current streak at now.
func (s *Store) GetLeaderboard(ctx context.Context, limit int, now time.Time) ([]LeaderboardEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT telegram_id, username, first_name, level, xp, streak_days, last_active_date, streak_freezes
		FROM users
		ORDER BY xp DESC, streak_days DESC, telegram_id ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	return scanLeaderboard(rows, now)
}

// GetUserRank returns 1-based XP rank for a user.
func (s *Store) GetUserRank(ctx context.Context, telegramID int64) (int, error) {
	var rank int
	err := s.sql.QueryRowContext(ctx, `
		SELECT 1 + COUNT(*)
		FROM users
		WHERE xp > (SELECT xp FROM users WHERE telegram_id = ?)
	`, telegramID).Scan(&rank)
	if err != nil {
		return 0, err
	}
	return rank, nil
}

// SaveQuizSession persists an active in-chat Telegram quiz state JSON blob.
func (s *Store) SaveQuizSession(ctx context.Context, telegramID int64, payloadJSON string) error {
	_, err := s.sql.ExecContext(ctx, `
		INSERT INTO user_quiz_sessions (telegram_id, payload_json, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(telegram_id) DO UPDATE SET
			payload_json = excluded.payload_json,
			updated_at = CURRENT_TIMESTAMP
	`, telegramID, payloadJSON)
	return err
}

// GetQuizSession retrieves the active in-chat quiz state JSON blob.
func (s *Store) GetQuizSession(ctx context.Context, telegramID int64) (string, error) {
	var payload string
	err := s.sql.QueryRowContext(ctx, `SELECT payload_json FROM user_quiz_sessions WHERE telegram_id = ?`, telegramID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return payload, err
}

// UpdateQuizSession replaces the quiz state only if it still equals oldPayload (compare-and-swap),
// so two concurrent button presses cannot both advance the same question.
func (s *Store) UpdateQuizSession(ctx context.Context, telegramID int64, oldPayload, newPayload string) (bool, error) {
	res, err := s.sql.ExecContext(ctx, `
		UPDATE user_quiz_sessions
		SET payload_json = ?, updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ? AND payload_json = ?
	`, newPayload, telegramID, oldPayload)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteQuizSession deletes the active in-chat quiz state and reports whether a session existed,
// letting callers finish (and reward) a quiz exactly once.
func (s *Store) DeleteQuizSession(ctx context.Context, telegramID int64) (bool, error) {
	res, err := s.sql.ExecContext(ctx, `DELETE FROM user_quiz_sessions WHERE telegram_id = ?`, telegramID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
