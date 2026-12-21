package db

import (
	"context"
	"time"
)

// ReferralBonusXP is granted to both referrer and invited learner once the invitee completes their first exercise.
const ReferralBonusXP = 50

// SetReferredBy records referrerID on a user if not already attributed and not a self-referral.
func (s *Store) SetReferredBy(ctx context.Context, telegramID, referrerID int64) (bool, error) {
	if referrerID <= 0 || referrerID == telegramID {
		return false, nil
	}
	var exists bool
	if err := s.sql.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE telegram_id = ?)`, referrerID).Scan(&exists); err != nil || !exists {
		return false, err
	}
	res, err := s.sql.ExecContext(ctx, `
		UPDATE users SET referred_by = ? WHERE telegram_id = ? AND referred_by = 0
	`, referrerID, telegramID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RewardReferralIfEligible awards ReferralBonusXP to both referrer and invitee once, when invitee has XP > 0.
func (s *Store) RewardReferralIfEligible(ctx context.Context, inviteeID int64, now time.Time) (rewarded bool, referrerID int64, err error) {
	tx, err := s.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var xp int
	var refBy int64
	var already int
	if err := tx.QueryRowContext(ctx, `
		SELECT xp, referred_by, referral_rewarded FROM users WHERE telegram_id = ?
	`, inviteeID).Scan(&xp, &refBy, &already); err != nil {
		return false, 0, err
	}
	if xp <= 0 || refBy <= 0 || already == 1 {
		return false, 0, nil
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE users SET referral_rewarded = 1 WHERE telegram_id = ? AND referral_rewarded = 0
	`, inviteeID)
	if err != nil {
		return false, 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, 0, nil
	}
	if err := addXPInTx(ctx, tx, inviteeID, ReferralBonusXP, 0, 0, now); err != nil {
		return false, 0, err
	}
	if err := addXPInTx(ctx, tx, refBy, ReferralBonusXP, 0, 0, now); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return true, refBy, nil
}

// CountReferrals returns how many invited friends earned the referral reward for referrerID.
func (s *Store) CountReferrals(ctx context.Context, referrerID int64) (int, error) {
	var n int
	err := s.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM users WHERE referred_by = ? AND referral_rewarded = 1
	`, referrerID).Scan(&n)
	return n, err
}
