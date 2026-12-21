package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MaxCustomWordsPerUser caps how many personal vocabulary entries a user can store.
const MaxCustomWordsPerUser = 200

// ErrCustomWordLimit is returned when a user already has MaxCustomWordsPerUser words.
var ErrCustomWordLimit = errors.New("custom word limit reached")

// CustomWord represents a personal flashcard created by a learner.
type CustomWord struct {
	ID        int64     `json:"id"`
	WordID    string    `json:"word_id"`
	Ru        string    `json:"ru"`
	Uz        string    `json:"uz"`
	ExampleRu string    `json:"example_ru"`
	ExampleUz string    `json:"example_uz"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateCustomWord inserts a personal word and immediately enrolls it in user_srs.
func (s *Store) CreateCustomWord(ctx context.Context, telegramID int64, ru, uz, exampleRu, exampleUz string, now time.Time) (CustomWord, error) {
	ru = strings.TrimSpace(ru)
	uz = strings.TrimSpace(uz)
	exampleRu = strings.TrimSpace(exampleRu)
	exampleUz = strings.TrimSpace(exampleUz)
	if ru == "" || uz == "" {
		return CustomWord{}, errors.New("ru and uz are required")
	}

	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return CustomWord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_custom_words WHERE telegram_id = ?`, telegramID).Scan(&count); err != nil {
		return CustomWord{}, err
	}
	if count >= MaxCustomWordsPerUser {
		return CustomWord{}, ErrCustomWordLimit
	}

	placeholder := fmt.Sprintf("cw_tmp_%d_%d", telegramID, now.UnixNano())
	res, err := tx.ExecContext(ctx, `
		INSERT INTO user_custom_words (telegram_id, word_id, ru, uz, example_ru, example_uz)
		VALUES (?, ?, ?, ?, ?, ?)
	`, telegramID, placeholder, ru, uz, exampleRu, exampleUz)
	if err != nil {
		return CustomWord{}, fmt.Errorf("insert custom word: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return CustomWord{}, err
	}
	wordID := fmt.Sprintf("cw_%d_%d", telegramID, id)
	if _, err := tx.ExecContext(ctx, `UPDATE user_custom_words SET word_id = ? WHERE id = ?`, wordID, id); err != nil {
		return CustomWord{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO user_srs (telegram_id, word_id, repetitions, interval_days, ease_factor, next_review_at, lapses)
		VALUES (?, ?, 0, 0, 2.5, ?, 0)
	`, telegramID, wordID, now.UTC()); err != nil {
		return CustomWord{}, fmt.Errorf("enroll custom word: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return CustomWord{}, err
	}
	return s.GetCustomWord(ctx, telegramID, wordID)
}

// GetCustomWord returns a user's personal word by word_id, or sql.ErrNoRows if missing.
func (s *Store) GetCustomWord(ctx context.Context, telegramID int64, wordID string) (CustomWord, error) {
	var w CustomWord
	err := s.sql.QueryRowContext(ctx, `
		SELECT id, word_id, ru, uz, example_ru, example_uz, created_at
		FROM user_custom_words
		WHERE telegram_id = ? AND word_id = ?
	`, telegramID, wordID).Scan(&w.ID, &w.WordID, &w.Ru, &w.Uz, &w.ExampleRu, &w.ExampleUz, &w.CreatedAt)
	if err != nil {
		return CustomWord{}, err
	}
	return w, nil
}

// ListCustomWords returns all personal words belonging to a user, newest first.
func (s *Store) ListCustomWords(ctx context.Context, telegramID int64) ([]CustomWord, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT id, word_id, ru, uz, example_ru, example_uz, created_at
		FROM user_custom_words
		WHERE telegram_id = ?
		ORDER BY id DESC
	`, telegramID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CustomWord, 0)
	for rows.Next() {
		var w CustomWord
		if err := rows.Scan(&w.ID, &w.WordID, &w.Ru, &w.Uz, &w.ExampleRu, &w.ExampleUz, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// HasCustomWordText checks whether text matches any Russian phrase or example in the user's personal words.
func (s *Store) HasCustomWordText(ctx context.Context, telegramID int64, text string) (bool, error) {
	var exists bool
	err := s.sql.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM user_custom_words
			WHERE telegram_id = ? AND (ru = ? OR example_ru = ?)
		)
	`, telegramID, strings.TrimSpace(text), strings.TrimSpace(text)).Scan(&exists)
	return exists, err
}

// DeleteCustomWord removes a personal word and its SRS card.
func (s *Store) DeleteCustomWord(ctx context.Context, telegramID int64, wordID string) (bool, error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `DELETE FROM user_custom_words WHERE telegram_id = ? AND word_id = ?`, telegramID, wordID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM user_srs WHERE telegram_id = ? AND word_id = ?`, telegramID, wordID)
	return true, tx.Commit()
}
