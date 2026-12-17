package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SRSCardRecord mirrors a row in user_srs.
type SRSCardRecord struct {
	TelegramID     int64
	WordID         string
	Repetitions    int
	IntervalDays   int
	EaseFactor     float64
	NextReviewAt   time.Time
	LastReviewedAt *time.Time
	Lapses         int
}

// SRSStats summarizes a user's flashcard deck progress.
type SRSStats struct {
	TotalEnrolled int `json:"total_enrolled"`
	DueNow        int `json:"due_now"`
	Mastered      int `json:"mastered"`
	ReviewedToday int `json:"reviewed_today"`
}

// QuizAttempt summarizes a completed quiz attempt.
type QuizAttempt struct {
	ID        int64     `json:"id"`
	QuizType  string    `json:"quiz_type"`
	Score     int       `json:"score"`
	Total     int       `json:"total"`
	XPEarned  int       `json:"xp_earned"`
	CreatedAt time.Time `json:"created_at"`
}

// CompleteLesson marks a lesson complete and awards xpReward only on the first completion.
func (s *Store) CompleteLesson(ctx context.Context, telegramID int64, lessonID string, xpReward int, now time.Time) (newlyCompleted bool, user User, err error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO user_lessons (telegram_id, lesson_id) VALUES (?, ?)
	`, telegramID, lessonID)
	if err != nil {
		return false, User{}, fmt.Errorf("insert user_lessons: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, User{}, err
	}
	newlyCompleted = affected > 0

	if newlyCompleted && xpReward > 0 {
		if err := addXPInTx(ctx, tx, telegramID, xpReward, 0, 0, now); err != nil {
			return false, User{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, User{}, err
	}
	user, err = s.GetUser(ctx, telegramID)
	return newlyCompleted, user, err
}

// ListCompletedLessons returns all lesson IDs completed by the user.
func (s *Store) ListCompletedLessons(ctx context.Context, telegramID int64) ([]string, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT lesson_id FROM user_lessons WHERE telegram_id = ? ORDER BY completed_at ASC
	`, telegramID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// EnrollWords adds up to limit unseen words from candidateWordIDs into user_srs due immediately.
func (s *Store) EnrollWords(ctx context.Context, telegramID int64, candidateWordIDs []string, limit int, now time.Time) (int, error) {
	if limit <= 0 || len(candidateWordIDs) == 0 {
		return 0, nil
	}
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	added := 0
	for _, wordID := range candidateWordIDs {
		if added >= limit {
			break
		}
		res, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO user_srs (telegram_id, word_id, repetitions, interval_days, ease_factor, next_review_at, lapses)
			VALUES (?, ?, 0, 0, 2.5, ?, 0)
		`, telegramID, wordID, now.UTC())
		if err != nil {
			return 0, fmt.Errorf("enroll word %s: %w", wordID, err)
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			added++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return added, nil
}

// GetDueCards returns up to limit cards whose next_review_at <= now.
func (s *Store) GetDueCards(ctx context.Context, telegramID int64, now time.Time, limit int) ([]SRSCardRecord, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT telegram_id, word_id, repetitions, interval_days, ease_factor, next_review_at, last_reviewed_at, lapses
		FROM user_srs
		WHERE telegram_id = ? AND next_review_at <= ?
		ORDER BY next_review_at ASC, word_id ASC
		LIMIT ?
	`, telegramID, now.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SRSCardRecord, 0)
	for rows.Next() {
		var c SRSCardRecord
		var last sql.NullTime
		if err := rows.Scan(&c.TelegramID, &c.WordID, &c.Repetitions, &c.IntervalDays, &c.EaseFactor, &c.NextReviewAt, &last, &c.Lapses); err != nil {
			return nil, err
		}
		if last.Valid {
			t := last.Time
			c.LastReviewedAt = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetSRSCard fetches a single SRS card for a user+word, or sql.ErrNoRows if not enrolled.
func (s *Store) GetSRSCard(ctx context.Context, telegramID int64, wordID string) (SRSCardRecord, error) {
	var c SRSCardRecord
	var last sql.NullTime
	err := s.sql.QueryRowContext(ctx, `
		SELECT telegram_id, word_id, repetitions, interval_days, ease_factor, next_review_at, last_reviewed_at, lapses
		FROM user_srs
		WHERE telegram_id = ? AND word_id = ?
	`, telegramID, wordID).Scan(&c.TelegramID, &c.WordID, &c.Repetitions, &c.IntervalDays, &c.EaseFactor, &c.NextReviewAt, &last, &c.Lapses)
	if err != nil {
		return SRSCardRecord{}, err
	}
	if last.Valid {
		t := last.Time
		c.LastReviewedAt = &t
	}
	return c, nil
}

// ErrCardNotDue is returned when a review targets a card that is not enrolled or not due yet.
var ErrCardNotDue = errors.New("srs card is not due")

// SaveSRSCard persists updated SM-2 state and awards review XP atomically, but only while the
// stored card is still due at now. Otherwise it changes nothing and returns ErrCardNotDue, so
// repeated or replayed reviews cannot farm XP.
//
// Review XP is paid at most once per card per Tashkent day: a card rated "Again" comes back in
// 10 minutes and is reviewed again, but that repeat review earns 0 XP. The XP actually awarded
// is returned.
func (s *Store) SaveSRSCard(ctx context.Context, card SRSCardRecord, xpEarned int, now time.Time) (User, int, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return User{}, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var lastReviewed sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT last_reviewed_at FROM user_srs
		WHERE telegram_id = ? AND word_id = ? AND next_review_at <= ?
	`, card.TelegramID, card.WordID, now.UTC()).Scan(&lastReviewed)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, 0, ErrCardNotDue
	}
	if err != nil {
		return User{}, 0, fmt.Errorf("select user_srs: %w", err)
	}
	if lastReviewed.Valid && !lastReviewed.Time.Before(LocalDayStart(now)) {
		xpEarned = 0
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE user_srs
		SET repetitions = ?,
		    interval_days = ?,
		    ease_factor = ?,
		    next_review_at = ?,
		    last_reviewed_at = ?,
		    lapses = ?
		WHERE telegram_id = ? AND word_id = ? AND next_review_at <= ?
	`, card.Repetitions, card.IntervalDays, card.EaseFactor, card.NextReviewAt.UTC(), now.UTC(), card.Lapses,
		card.TelegramID, card.WordID, now.UTC())
	if err != nil {
		return User{}, 0, fmt.Errorf("update user_srs: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, 0, err
	} else if n == 0 {
		return User{}, 0, ErrCardNotDue
	}

	if err := addXPInTx(ctx, tx, card.TelegramID, xpEarned, 1, 0, now); err != nil {
		return User{}, 0, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, 0, err
	}
	user, err := s.GetUser(ctx, card.TelegramID)
	return user, xpEarned, err
}

// GetSRSStats returns enrolled, due, mastered (>=21d), and reviewed-today counts.
func (s *Store) GetSRSStats(ctx context.Context, telegramID int64, now time.Time) (SRSStats, error) {
	var stats SRSStats
	err := s.sql.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN next_review_at <= ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN interval_days >= 21 THEN 1 ELSE 0 END), 0)
		FROM user_srs
		WHERE telegram_id = ?
	`, now.UTC(), telegramID).Scan(&stats.TotalEnrolled, &stats.DueNow, &stats.Mastered)
	if err != nil {
		return SRSStats{}, err
	}

	act, err := s.GetTodayActivity(ctx, telegramID, now)
	if err != nil {
		return SRSStats{}, err
	}
	stats.ReviewedToday = act.WordsReviewed
	return stats, nil
}

// RecordQuizAttempt stores a completed quiz attempt and updates XP/streak/daily_activity.
func (s *Store) RecordQuizAttempt(ctx context.Context, telegramID int64, quizType string, score, total, xpEarned int, now time.Time) (User, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO quiz_attempts (telegram_id, quiz_type, score, total, xp_earned)
		VALUES (?, ?, ?, ?, ?)
	`, telegramID, quizType, score, total, xpEarned); err != nil {
		return User{}, fmt.Errorf("insert quiz_attempts: %w", err)
	}

	if err := addXPInTx(ctx, tx, telegramID, xpEarned, 0, 1, now); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.GetUser(ctx, telegramID)
}

// GetRecentQuizAttempts returns the most recent quiz attempts for a user.
func (s *Store) GetRecentQuizAttempts(ctx context.Context, telegramID int64, limit int) ([]QuizAttempt, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT id, quiz_type, score, total, xp_earned, created_at
		FROM quiz_attempts
		WHERE telegram_id = ?
		ORDER BY id DESC
		LIMIT ?
	`, telegramID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]QuizAttempt, 0)
	for rows.Next() {
		var a QuizAttempt
		if err := rows.Scan(&a.ID, &a.QuizType, &a.Score, &a.Total, &a.XPEarned, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// IsNotFound reports whether err is sql.ErrNoRows.
func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
