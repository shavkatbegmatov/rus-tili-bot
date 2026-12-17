package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrNoQuizSession is returned when a Mini App quiz is submitted without a matching issued session.
var ErrNoQuizSession = errors.New("no active quiz session")

// SaveWebQuizSession records the questions issued to a user for quizType, replacing any earlier one.
func (s *Store) SaveWebQuizSession(ctx context.Context, telegramID int64, quizType string, questionIDs []string) error {
	raw, err := json.Marshal(questionIDs)
	if err != nil {
		return err
	}
	_, err = s.sql.ExecContext(ctx, `
		INSERT INTO web_quiz_sessions (telegram_id, quiz_type, question_ids_json, created_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(telegram_id, quiz_type) DO UPDATE SET
			question_ids_json = excluded.question_ids_json,
			created_at = CURRENT_TIMESTAMP
	`, telegramID, quizType, string(raw))
	if err != nil {
		return fmt.Errorf("save web quiz session: %w", err)
	}
	return nil
}

// CountQuizAttemptsToday counts the user's recorded attempts of quizType since midnight Tashkent time.
func (s *Store) CountQuizAttemptsToday(ctx context.Context, telegramID int64, quizType string, now time.Time) (int, error) {
	local := now.In(TashkentTZ)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, TashkentTZ).UTC()
	var n int
	// created_at is SQLite CURRENT_TIMESTAMP text in UTC ("YYYY-MM-DD HH:MM:SS"), so compare as text.
	err := s.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quiz_attempts
		WHERE telegram_id = ? AND quiz_type = ? AND created_at >= ?
	`, telegramID, quizType, dayStart.Format("2006-01-02 15:04:05")).Scan(&n)
	return n, err
}

// TakeWebQuizSession atomically returns and deletes the issued questions, so each quiz is graded once.
func (s *Store) TakeWebQuizSession(ctx context.Context, telegramID int64, quizType string) ([]string, error) {
	var raw string
	err := s.sql.QueryRowContext(ctx, `
		DELETE FROM web_quiz_sessions
		WHERE telegram_id = ? AND quiz_type = ?
		RETURNING question_ids_json
	`, telegramID, quizType).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoQuizSession
	}
	if err != nil {
		return nil, fmt.Errorf("take web quiz session: %w", err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("decode web quiz session: %w", err)
	}
	return ids, nil
}
