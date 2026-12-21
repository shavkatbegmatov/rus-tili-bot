package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Duel represents a shareable 5-question friend challenge.
type Duel struct {
	Code        string   `json:"code"`
	CreatorID   int64    `json:"-"`
	Level       string   `json:"level"`
	QuestionIDs []string `json:"question_ids"`
	CreatedAt   time.Time `json:"created_at"`
}

// DuelEntry is one participant's score in a duel.
type DuelEntry struct {
	TelegramID  int64     `json:"-"`
	FirstName   string    `json:"first_name"`
	Score       int       `json:"score"`
	Total       int       `json:"total"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// ErrDuelNotFound is returned when a duel code does not exist.
var ErrDuelNotFound = errors.New("duel not found")

// CreateDuel creates a new shareable quiz challenge with a random 8-char code.
func (s *Store) CreateDuel(ctx context.Context, creatorID int64, level string, questionIDs []string) (Duel, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return Duel{}, err
	}
	code := hex.EncodeToString(buf[:])
	raw, err := json.Marshal(questionIDs)
	if err != nil {
		return Duel{}, err
	}
	_, err = s.sql.ExecContext(ctx, `
		INSERT INTO quiz_challenges (code, creator_id, level, question_ids_json)
		VALUES (?, ?, ?, ?)
	`, code, creatorID, level, string(raw))
	if err != nil {
		return Duel{}, fmt.Errorf("create duel: %w", err)
	}
	return Duel{Code: code, CreatorID: creatorID, Level: level, QuestionIDs: questionIDs, CreatedAt: time.Now()}, nil
}

// GetDuel loads a duel by its share code.
func (s *Store) GetDuel(ctx context.Context, code string) (Duel, error) {
	var d Duel
	var raw string
	err := s.sql.QueryRowContext(ctx, `
		SELECT code, creator_id, level, question_ids_json, created_at
		FROM quiz_challenges WHERE code = ?
	`, code).Scan(&d.Code, &d.CreatorID, &d.Level, &raw, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Duel{}, ErrDuelNotFound
	}
	if err != nil {
		return Duel{}, err
	}
	if err := json.Unmarshal([]byte(raw), &d.QuestionIDs); err != nil {
		return Duel{}, err
	}
	return d, nil
}

// RecordDuelEntry stores a participant's score once (returns false if they already submitted).
func (s *Store) RecordDuelEntry(ctx context.Context, code string, telegramID int64, firstName string, score, total int, xpReward int, now time.Time) (recorded bool, user User, err error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO quiz_challenge_entries (code, telegram_id, first_name, score, total)
		VALUES (?, ?, ?, ?, ?)
	`, code, telegramID, firstName, score, total)
	if err != nil {
		return false, User{}, err
	}
	n, _ := res.RowsAffected()
	recorded = n > 0
	if recorded && xpReward > 0 {
		if err := addXPInTx(ctx, tx, telegramID, xpReward, 0, 1, now); err != nil {
			return false, User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, User{}, err
	}
	u, err := s.GetUser(ctx, telegramID)
	return recorded, u, err
}

// ListDuelEntries returns duel participants ordered by highest score then earliest submission.
func (s *Store) ListDuelEntries(ctx context.Context, code string) ([]DuelEntry, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT telegram_id, first_name, score, total, submitted_at
		FROM quiz_challenge_entries
		WHERE code = ?
		ORDER BY score DESC, submitted_at ASC
	`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DuelEntry, 0)
	for rows.Next() {
		var e DuelEntry
		if err := rows.Scan(&e.TelegramID, &e.FirstName, &e.Score, &e.Total, &e.SubmittedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
