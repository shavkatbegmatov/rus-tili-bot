package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// maxStoredAIMessages is kept per (user, mode); a full role-play is the opening line plus 8 exchanges.
const maxStoredAIMessages = 20

// AIMessage represents one chat turn stored in SQLite.
type AIMessage struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// AddAIMessage inserts a message for (telegramID, mode) and trims older turns beyond maxStoredAIMessages.
func (s *Store) AddAIMessage(ctx context.Context, telegramID int64, mode, role, content string) error {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ai_messages (telegram_id, mode, role, content)
		VALUES (?, ?, ?, ?)
	`, telegramID, mode, role, content); err != nil {
		return fmt.Errorf("insert ai_messages: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM ai_messages
		WHERE telegram_id = ? AND mode = ? AND id NOT IN (
			SELECT id FROM ai_messages
			WHERE telegram_id = ? AND mode = ?
			ORDER BY id DESC
			LIMIT ?
		)
	`, telegramID, mode, telegramID, mode, maxStoredAIMessages); err != nil {
		return fmt.Errorf("trim ai_messages: %w", err)
	}

	return tx.Commit()
}

// ListAIMessages returns recent messages for (telegramID, mode) in chronological order.
func (s *Store) ListAIMessages(ctx context.Context, telegramID int64, mode string, limit int) ([]AIMessage, error) {
	if limit <= 0 || limit > maxStoredAIMessages {
		limit = maxStoredAIMessages
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT id, role, content, created_at FROM (
			SELECT id, role, content, created_at
			FROM ai_messages
			WHERE telegram_id = ? AND mode = ?
			ORDER BY id DESC
			LIMIT ?
		) sub
		ORDER BY id ASC
	`, telegramID, mode, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AIMessage, 0)
	for rows.Next() {
		var m AIMessage
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ClearAIMessages deletes stored conversation history for (telegramID, mode).
func (s *Store) ClearAIMessages(ctx context.Context, telegramID int64, mode string) error {
	_, err := s.DeleteAIMessages(ctx, telegramID, mode)
	return err
}

// DeleteAIMessages deletes the history for (telegramID, mode) and reports how many messages it removed,
// so that of two concurrent callers only one sees the history as its own.
func (s *Store) DeleteAIMessages(ctx context.Context, telegramID int64, mode string) (int64, error) {
	res, err := s.sql.ExecContext(ctx, `DELETE FROM ai_messages WHERE telegram_id = ? AND mode = ?`, telegramID, mode)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// HasAIModelReply reports whether content is one of the user's stored AI tutor replies.
func (s *Store) HasAIModelReply(ctx context.Context, telegramID int64, content string) (bool, error) {
	var exists bool
	err := s.sql.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM ai_messages
			WHERE telegram_id = ? AND role = 'model' AND content = ?
		)
	`, telegramID, content).Scan(&exists)
	return exists, err
}

// LatestAIModelReply returns the user's most recent AI tutor reply in any mode, or "" if there is none.
func (s *Store) LatestAIModelReply(ctx context.Context, telegramID int64) (string, error) {
	var content string
	err := s.sql.QueryRowContext(ctx, `
		SELECT content FROM ai_messages
		WHERE telegram_id = ? AND role = 'model'
		ORDER BY id DESC
		LIMIT 1
	`, telegramID).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return content, err
}

// RefundAIRequest returns one AI request to the daily quota of the day of at (used when the AI call failed).
func (s *Store) RefundAIRequest(ctx context.Context, telegramID int64, at time.Time) error {
	_, err := s.sql.ExecContext(ctx, `
		UPDATE daily_activity
		SET ai_requests = ai_requests - 1
		WHERE telegram_id = ? AND activity_date = ? AND ai_requests > 0
	`, telegramID, LocalDateString(at))
	return err
}

// CheckAndIncrementAIRateLimit enforces daily_activity.ai_requests < dailyLimit and increments it on success.
func (s *Store) CheckAndIncrementAIRateLimit(ctx context.Context, telegramID int64, dailyLimit int, now time.Time) (allowed bool, remaining int, err error) {
	today := LocalDateString(now)
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var used int
	err = tx.QueryRowContext(ctx, `
		SELECT ai_requests FROM daily_activity WHERE telegram_id = ? AND activity_date = ?
	`, telegramID, today).Scan(&used)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, 0, err
	}

	if used >= dailyLimit {
		return false, 0, nil
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO daily_activity (telegram_id, activity_date, ai_requests)
		VALUES (?, ?, 1)
		ON CONFLICT(telegram_id, activity_date) DO UPDATE SET
			ai_requests = daily_activity.ai_requests + 1
	`, telegramID, today); err != nil {
		return false, 0, err
	}

	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return true, dailyLimit - (used + 1), nil
}
