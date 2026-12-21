package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SaveVerbSession stores the active verb-trainer drill set for the user.
func (s *Store) SaveVerbSession(ctx context.Context, telegramID int64, payloadJSON string) error {
	_, err := s.sql.ExecContext(ctx, `
		INSERT INTO verb_sessions (telegram_id, payload_json, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(telegram_id) DO UPDATE SET
			payload_json = excluded.payload_json,
			updated_at = CURRENT_TIMESTAMP
	`, telegramID, payloadJSON)
	if err != nil {
		return fmt.Errorf("save verb session: %w", err)
	}
	return nil
}

// GetVerbSession returns the active verb-trainer session JSON, or "" when none exists.
func (s *Store) GetVerbSession(ctx context.Context, telegramID int64) (string, error) {
	var payload string
	err := s.sql.QueryRowContext(ctx, `SELECT payload_json FROM verb_sessions WHERE telegram_id = ?`, telegramID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return payload, err
}

// DeleteVerbSession deletes the verb session only if it still equals payload.
func (s *Store) DeleteVerbSession(ctx context.Context, telegramID int64, payload string) (bool, error) {
	res, err := s.sql.ExecContext(ctx, `DELETE FROM verb_sessions WHERE telegram_id = ? AND payload_json = ?`, telegramID, payload)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// AnswerVerbItem advances the verb session (CAS) and records the answer atomically.
func (s *Store) AnswerVerbItem(ctx context.Context, telegramID int64, oldPayload, newPayload, itemID string, correct bool, now time.Time) (bool, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE verb_sessions
		SET payload_json = ?, updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ? AND payload_json = ?
	`, newPayload, telegramID, oldPayload)
	if err != nil {
		return false, fmt.Errorf("update verb session: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}

	right, wrong, review := 0, 1, 1
	if correct {
		right, wrong, review = 1, 0, 0
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_verb_items (telegram_id, item_id, correct, wrong, needs_review, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(telegram_id, item_id) DO UPDATE SET
			correct = user_verb_items.correct + excluded.correct,
			wrong = user_verb_items.wrong + excluded.wrong,
			needs_review = excluded.needs_review,
			updated_at = excluded.updated_at
	`, telegramID, itemID, right, wrong, review, now.UTC()); err != nil {
		return false, fmt.Errorf("record verb answer: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// RecordVerbAnswers saves a batch of verb-trainer answers atomically (used by the Mini App).
func (s *Store) RecordVerbAnswers(ctx context.Context, telegramID int64, results []CaseItemResult, now time.Time) error {
	if len(results) == 0 {
		return nil
	}
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, r := range results {
		right, wrong, review := 0, 1, 1
		if r.Correct {
			right, wrong, review = 1, 0, 0
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO user_verb_items (telegram_id, item_id, correct, wrong, needs_review, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(telegram_id, item_id) DO UPDATE SET
				correct = user_verb_items.correct + excluded.correct,
				wrong = user_verb_items.wrong + excluded.wrong,
				needs_review = excluded.needs_review,
				updated_at = excluded.updated_at
		`, telegramID, r.ItemID, right, wrong, review, now.UTC()); err != nil {
			return fmt.Errorf("record verb answer %s: %w", r.ItemID, err)
		}
	}
	return tx.Commit()
}

// VerbItemStats returns the user's answer record for every verb drill they have answered.
func (s *Store) VerbItemStats(ctx context.Context, telegramID int64) (map[string]CaseItemStat, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT item_id, correct, wrong, needs_review FROM user_verb_items WHERE telegram_id = ?
	`, telegramID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]CaseItemStat)
	for rows.Next() {
		var id string
		var st CaseItemStat
		var review int
		if err := rows.Scan(&id, &st.Correct, &st.Wrong, &review); err != nil {
			return nil, err
		}
		st.NeedsReview = review == 1
		out[id] = st
	}
	return out, rows.Err()
}

// VerbReviewItems returns up to limit verb drill IDs needing review.
func (s *Store) VerbReviewItems(ctx context.Context, telegramID int64, limit int) ([]string, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT item_id FROM user_verb_items
		WHERE telegram_id = ? AND needs_review = 1
		ORDER BY updated_at ASC, item_id ASC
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
