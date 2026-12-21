package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// CaseItemStat is a user's answer record for one case-trainer drill.
type CaseItemStat struct {
	Correct     int
	Wrong       int
	NeedsReview bool
}

// SaveCaseSession stores the case-trainer drill set the user is answering, replacing any earlier one.
func (s *Store) SaveCaseSession(ctx context.Context, telegramID int64, payloadJSON string) error {
	_, err := s.sql.ExecContext(ctx, `
		INSERT INTO case_sessions (telegram_id, payload_json, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(telegram_id) DO UPDATE SET
			payload_json = excluded.payload_json,
			updated_at = CURRENT_TIMESTAMP
	`, telegramID, payloadJSON)
	if err != nil {
		return fmt.Errorf("save case session: %w", err)
	}
	return nil
}

// GetCaseSession returns the active case-trainer session JSON, or "" when there is none.
func (s *Store) GetCaseSession(ctx context.Context, telegramID int64) (string, error) {
	var payload string
	err := s.sql.QueryRowContext(ctx, `SELECT payload_json FROM case_sessions WHERE telegram_id = ?`, telegramID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return payload, err
}

// DeleteCaseSession removes the case-trainer session if it still equals payload and reports whether
// it did, so a finished session is rewarded exactly once and a newer session is never removed.
func (s *Store) DeleteCaseSession(ctx context.Context, telegramID int64, payload string) (bool, error) {
	res, err := s.sql.ExecContext(ctx, `DELETE FROM case_sessions WHERE telegram_id = ? AND payload_json = ?`, telegramID, payload)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// AnswerCaseItem advances the session from oldPayload to newPayload (compare-and-swap) and records
// the answer to itemID in one transaction. It returns false, recording nothing, when the session
// changed meanwhile, so a double tap on one question counts once.
func (s *Store) AnswerCaseItem(ctx context.Context, telegramID int64, oldPayload, newPayload, itemID string, correct bool, now time.Time) (bool, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE case_sessions
		SET payload_json = ?, updated_at = CURRENT_TIMESTAMP
		WHERE telegram_id = ? AND payload_json = ?
	`, newPayload, telegramID, oldPayload)
	if err != nil {
		return false, fmt.Errorf("update case session: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}

	right, wrong, review := 0, 1, 1
	if correct {
		right, wrong, review = 1, 0, 0
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_case_items (telegram_id, item_id, correct, wrong, needs_review, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(telegram_id, item_id) DO UPDATE SET
			correct = user_case_items.correct + excluded.correct,
			wrong = user_case_items.wrong + excluded.wrong,
			needs_review = excluded.needs_review,
			updated_at = excluded.updated_at
	`, telegramID, itemID, right, wrong, review, now.UTC()); err != nil {
		return false, fmt.Errorf("record case answer: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// CaseItemResult records the outcome of one answered case-trainer drill.
type CaseItemResult struct {
	ItemID  string
	Correct bool
}

// RecordCaseAnswers saves a batch of case-trainer answers atomically (used by the Mini App).
func (s *Store) RecordCaseAnswers(ctx context.Context, telegramID int64, results []CaseItemResult, now time.Time) error {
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
			INSERT INTO user_case_items (telegram_id, item_id, correct, wrong, needs_review, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(telegram_id, item_id) DO UPDATE SET
				correct = user_case_items.correct + excluded.correct,
				wrong = user_case_items.wrong + excluded.wrong,
				needs_review = excluded.needs_review,
				updated_at = excluded.updated_at
		`, telegramID, r.ItemID, right, wrong, review, now.UTC()); err != nil {
			return fmt.Errorf("record case answer %s: %w", r.ItemID, err)
		}
	}
	return tx.Commit()
}

// CaseItemStats returns the user's answer record for every drill they have answered, by drill ID.
func (s *Store) CaseItemStats(ctx context.Context, telegramID int64) (map[string]CaseItemStat, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT item_id, correct, wrong, needs_review FROM user_case_items WHERE telegram_id = ?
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

// CaseReviewItems returns up to limit drill IDs the user last answered wrong, oldest mistake first.
func (s *Store) CaseReviewItems(ctx context.Context, telegramID int64, limit int) ([]string, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT item_id FROM user_case_items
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
