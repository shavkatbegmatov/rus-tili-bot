package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// ExamFirstPassXP rewards passing a level's timed exam for the first time.
	ExamFirstPassXP = 100
	// ExamPracticeXP rewards completing a repeat or non-passing exam attempt with score > 0.
	ExamPracticeXP = 20
)

// ExamAttempt records one completed timed level exam.
type ExamAttempt struct {
	ID          int64     `json:"id"`
	Level       string    `json:"level"`
	Score       int       `json:"score"`
	Total       int       `json:"total"`
	Passed      bool      `json:"passed"`
	DurationSec int       `json:"duration_sec"`
	CreatedAt   time.Time `json:"created_at"`
}

// RecordExamAttempt stores a completed exam attempt and awards XP atomically.
func (s *Store) RecordExamAttempt(ctx context.Context, telegramID int64, level string, score, total int, passed bool, durationSec int, now time.Time) (firstPass bool, xpAwarded int, user User, err error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	alreadyPassed := false
	if passed {
		_ = tx.QueryRowContext(ctx, `
			SELECT EXISTS(SELECT 1 FROM user_exams WHERE telegram_id = ? AND level = ? AND passed = 1)
		`, telegramID, level).Scan(&alreadyPassed)
		firstPass = !alreadyPassed
	}

	passedInt := 0
	if passed {
		passedInt = 1
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_exams (telegram_id, level, score, total, passed, duration_sec)
		VALUES (?, ?, ?, ?, ?, ?)
	`, telegramID, level, score, total, passedInt, durationSec); err != nil {
		return false, 0, User{}, fmt.Errorf("insert exam attempt: %w", err)
	}

	if firstPass {
		xpAwarded = ExamFirstPassXP
	} else if score > 0 {
		xpAwarded = ExamPracticeXP
	}
	if err := addXPInTx(ctx, tx, telegramID, xpAwarded, 0, 1, now); err != nil {
		return false, 0, User{}, err
	}
	if err := tx.Commit(); err != nil {
		return false, 0, User{}, err
	}
	u, err := s.GetUser(ctx, telegramID)
	return firstPass, xpAwarded, u, err
}

// ListPassedExamLevels returns distinct level codes where the user passed the timed exam.
func (s *Store) ListPassedExamLevels(ctx context.Context, telegramID int64) ([]string, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT DISTINCT level FROM user_exams WHERE telegram_id = ? AND passed = 1 ORDER BY level
	`, telegramID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var lvl string
		if err := rows.Scan(&lvl); err != nil {
			return nil, err
		}
		out = append(out, lvl)
	}
	return out, rows.Err()
}

// ListRecentExams returns the user's newest exam attempts up to limit.
func (s *Store) ListRecentExams(ctx context.Context, telegramID int64, limit int) ([]ExamAttempt, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.sql.QueryContext(ctx, `
		SELECT id, level, score, total, passed, duration_sec, created_at
		FROM user_exams
		WHERE telegram_id = ?
		ORDER BY id DESC
		LIMIT ?
	`, telegramID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ExamAttempt, 0)
	for rows.Next() {
		var a ExamAttempt
		var passedInt int
		if err := rows.Scan(&a.ID, &a.Level, &a.Score, &a.Total, &passedInt, &a.DurationSec, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Passed = passedInt == 1
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetWordAnalysis returns a cached AI word analysis for the normalized wordKey, if present.
func (s *Store) GetWordAnalysis(ctx context.Context, wordKey string) (string, bool, error) {
	var text string
	err := s.sql.QueryRowContext(ctx, `
		SELECT analysis_uz FROM word_analyses WHERE word_key = ?
	`, wordKey).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return text, true, nil
}

// SaveWordAnalysis caches an AI word analysis under wordKey.
func (s *Store) SaveWordAnalysis(ctx context.Context, wordKey, analysis string) error {
	_, err := s.sql.ExecContext(ctx, `
		INSERT INTO word_analyses (word_key, analysis_uz, created_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(word_key) DO UPDATE SET
			analysis_uz = excluded.analysis_uz,
			created_at = CURRENT_TIMESTAMP
	`, wordKey, analysis)
	return err
}
