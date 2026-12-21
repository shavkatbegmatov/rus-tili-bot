package db

import (
	"context"
	"fmt"
	"time"
)

// CompleteStory records a completed story and awards xpReward only on the first completion.
func (s *Store) CompleteStory(ctx context.Context, telegramID int64, storyID string, score, total, xpReward int, now time.Time) (newlyCompleted bool, user User, err error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO user_stories (telegram_id, story_id, score, total)
		VALUES (?, ?, ?, ?)
	`, telegramID, storyID, score, total)
	if err != nil {
		return false, User{}, fmt.Errorf("insert user_stories: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, User{}, err
	}
	newlyCompleted = n > 0
	if !newlyCompleted {
		_, _ = tx.ExecContext(ctx, `
			UPDATE user_stories SET score = CASE WHEN ? > score THEN ? ELSE score END, total = ?
			WHERE telegram_id = ? AND story_id = ?
		`, score, score, total, telegramID, storyID)
	}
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

// ListCompletedStories returns all story IDs completed by the user.
func (s *Store) ListCompletedStories(ctx context.Context, telegramID int64) ([]string, error) {
	rows, err := s.sql.QueryContext(ctx, `
		SELECT story_id FROM user_stories WHERE telegram_id = ? ORDER BY completed_at ASC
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
