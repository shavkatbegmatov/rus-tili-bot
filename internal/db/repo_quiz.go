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
	dayStart := LocalDayStart(now).UTC()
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

// QuizMistakeResult records the outcome of one answered quiz question.
type QuizMistakeResult struct {
	QuestionID string
	Correct    bool
}

// RecordQuizMistakes updates user_quiz_mistakes atomically: wrong answers set needs_review=1
// and increment wrong_count; correct answers clear needs_review=0 if the question was tracked.
func (s *Store) RecordQuizMistakes(ctx context.Context, telegramID int64, results []QuizMistakeResult, now time.Time) error {
	if len(results) == 0 {
		return nil
	}
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, r := range results {
		if r.Correct {
			if _, err := tx.ExecContext(ctx, `
				UPDATE user_quiz_mistakes
				SET needs_review = 0, updated_at = ?
				WHERE telegram_id = ? AND question_id = ? AND needs_review = 1
			`, now.UTC(), telegramID, r.QuestionID); err != nil {
				return fmt.Errorf("clear quiz mistake %s: %w", r.QuestionID, err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO user_quiz_mistakes (telegram_id, question_id, wrong_count, needs_review, updated_at)
			VALUES (?, ?, 1, 1, ?)
			ON CONFLICT(telegram_id, question_id) DO UPDATE SET
				wrong_count = user_quiz_mistakes.wrong_count + 1,
				needs_review = 1,
				updated_at = excluded.updated_at
		`, telegramID, r.QuestionID, now.UTC()); err != nil {
			return fmt.Errorf("record quiz mistake %s: %w", r.QuestionID, err)
		}
	}
	return tx.Commit()
}

// ListQuizMistakes returns up to limit question IDs marked needs_review=1, oldest first.
func (s *Store) ListQuizMistakes(ctx context.Context, telegramID int64, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT question_id FROM user_quiz_mistakes
		WHERE telegram_id = ? AND needs_review = 1
		ORDER BY updated_at ASC, question_id ASC
		LIMIT ?
	`, telegramID, limit)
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

// CountQuizMistakes returns how many quiz questions currently need review for the user.
func (s *Store) CountQuizMistakes(ctx context.Context, telegramID int64) (int, error) {
	var n int
	err := s.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM user_quiz_mistakes WHERE telegram_id = ? AND needs_review = 1
	`, telegramID).Scan(&n)
	return n, err
}
