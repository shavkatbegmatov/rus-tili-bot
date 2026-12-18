package db

import (
	"slices"
	"testing"
	"time"
)

// setTimes overrides created_at/updated_at, which SQLite fills from the real clock.
func setTimes(t *testing.T, s *Store, id int64, created, updated time.Time) {
	t.Helper()
	if _, err := s.sql.ExecContext(t.Context(), `UPDATE users SET created_at = ?, updated_at = ? WHERE telegram_id = ?`,
		sqlTimestamp(created), sqlTimestamp(updated), id); err != nil {
		t.Fatalf("set times: %v", err)
	}
}

func candidateIDs(t *testing.T, s *Store, q ReminderQuery) []int64 {
	t.Helper()
	cands, err := s.ReminderCandidates(t.Context(), q)
	if err != nil {
		t.Fatalf("ReminderCandidates: %v", err)
	}
	ids := make([]int64, 0, len(cands))
	for _, c := range cands {
		ids = append(ids, c.TelegramID)
	}
	return ids
}

func TestReminderCandidatesAndClaim(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()
	ctx := t.Context()

	now := time.Date(2026, 12, 18, 20, 5, 0, 0, TashkentTZ)
	yesterday := now.AddDate(0, 0, -1)
	longAgo := now.AddDate(0, 0, -30)
	quiet := now.Add(-3 * time.Hour)

	mk := func(id int64) {
		if _, err := store.UpsertUser(ctx, id, "", "User"); err != nil {
			t.Fatalf("UpsertUser %d: %v", id, err)
		}
	}
	// 1: studied yesterday (streak alive), has a due card -> reminded.
	mk(1)
	if _, err := store.AddXPAndUpdateStreak(ctx, 1, 10, 0, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnrollWords(ctx, 1, []string{"w1", "w2"}, 10, yesterday); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 1, longAgo, quiet)
	// 2: already met today's goal -> not reminded.
	mk(2)
	if _, err := store.AddXPAndUpdateStreak(ctx, 2, 60, 0, 0, now); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 2, longAgo, quiet)
	// 3: studied today but below goal -> reminded.
	mk(3)
	if _, err := store.AddXPAndUpdateStreak(ctx, 3, 20, 0, 0, now); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 3, longAgo, quiet)
	// 4: reminders off.
	mk(4)
	if _, err := store.AddXPAndUpdateStreak(ctx, 4, 10, 0, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReminderHour(ctx, 4, ReminderOff); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 4, longAgo, quiet)
	// 5: blocked the bot.
	mk(5)
	if _, err := store.AddXPAndUpdateStreak(ctx, 5, 10, 0, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := store.SetBotBlocked(ctx, 5, true); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 5, longAgo, quiet)
	// 6: last studied 10 days ago -> left, not reminded.
	mk(6)
	if _, err := store.AddXPAndUpdateStreak(ctx, 6, 10, 0, 0, now.AddDate(0, 0, -10)); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 6, longAgo, now.AddDate(0, 0, -10))
	// 7: joined 2 days ago, never studied -> reminded.
	mk(7)
	setTimes(t, store, 7, now.AddDate(0, 0, -2), now.AddDate(0, 0, -2))
	// 8: joined 30 days ago, never studied -> not reminded.
	mk(8)
	setTimes(t, store, 8, longAgo, longAgo)
	// 9: used the bot 10 minutes ago -> studying now, not reminded.
	mk(9)
	if _, err := store.AddXPAndUpdateStreak(ctx, 9, 10, 0, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 9, longAgo, now.Add(-10*time.Minute))
	// 10: wants reminders at 09:00.
	mk(10)
	if _, err := store.AddXPAndUpdateStreak(ctx, 10, 10, 0, 0, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReminderHour(ctx, 10, 9); err != nil {
		t.Fatal(err)
	}
	setTimes(t, store, 10, longAgo, quiet)

	q := ReminderQuery{Now: now, Hour: 20, ActiveWithin: 7 * 24 * time.Hour, QuietFor: time.Hour, Limit: 50}
	if got := candidateIDs(t, store, q); !slices.Equal(got, []int64{1, 3, 7}) {
		t.Fatalf("candidates at 20:00 = %v, want [1 3 7]", got)
	}

	cands, err := store.ReminderCandidates(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	c1 := cands[0]
	if c1.StreakDays != 1 || c1.LastActive != LocalDateString(yesterday) || c1.DueCards != 2 || c1.DailyGoalXP != 50 || c1.XPToday != 0 {
		t.Fatalf("candidate 1 = %+v", c1)
	}
	if c3 := cands[1]; c3.XPToday != 20 || c3.LastActive != LocalDateString(now) {
		t.Fatalf("candidate 3 = %+v", c3)
	}

	// Claiming is once per Tashkent day.
	ok, err := store.ClaimReminder(ctx, 1, now)
	if err != nil || !ok {
		t.Fatalf("first claim: ok=%v err=%v", ok, err)
	}
	if ok, _ := store.ClaimReminder(ctx, 1, now.Add(10*time.Minute)); ok {
		t.Fatalf("second claim on the same day should fail")
	}
	if got := candidateIDs(t, store, q); !slices.Equal(got, []int64{3, 7}) {
		t.Fatalf("after claim = %v, want [3 7]", got)
	}
	// Limit pages through the list.
	q.Limit = 1
	if got := candidateIDs(t, store, q); !slices.Equal(got, []int64{3}) {
		t.Fatalf("limit 1 = %v", got)
	}

	q.Hour, q.Limit = 9, 50
	if got := candidateIDs(t, store, q); !slices.Equal(got, []int64{10}) {
		t.Fatalf("candidates at 09:00 = %v, want [10]", got)
	}

	if ok, _ := store.ClaimReminder(ctx, 1, now.AddDate(0, 0, 1)); !ok {
		t.Fatalf("claim on the next day should succeed")
	}

	if err := store.SetReminderHour(ctx, 1, 24); err == nil {
		t.Fatalf("hour 24 should be rejected")
	}
	u, err := store.GetUser(ctx, 4)
	if err != nil || u.ReminderHour != ReminderOff {
		t.Fatalf("user 4 reminder hour = %d (err=%v)", u.ReminderHour, err)
	}
	u, err = store.GetUser(ctx, 5)
	if err != nil || !u.BotBlocked || u.ReminderHour != 20 {
		t.Fatalf("user 5 = %+v (err=%v)", u, err)
	}
}

// Existing databases get the reminder columns with their defaults on upgrade.
func TestReminderMigrationUpgradesExistingRows(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := t.Context()
	if _, err := store.UpsertUser(ctx, 42, "", "Old"); err != nil {
		t.Fatal(err)
	}
	// Turn the database back into its pre-003 shape.
	for _, stmt := range []string{
		`DROP INDEX idx_users_reminder_hour`,
		`DROP INDEX idx_daily_activity_date`,
		`ALTER TABLE users DROP COLUMN reminder_hour`,
		`ALTER TABLE users DROP COLUMN last_reminder_date`,
		`ALTER TABLE users DROP COLUMN bot_blocked`,
		`DELETE FROM schema_migrations WHERE version = 3`,
	} {
		if _, err := store.sql.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	store.Close()

	store, err = Open(dir)
	if err != nil {
		t.Fatalf("reopen with migration 003: %v", err)
	}
	defer store.Close()
	u, err := store.GetUser(ctx, 42)
	if err != nil || u.ReminderHour != 20 || u.BotBlocked || u.FirstName != "Old" {
		t.Fatalf("upgraded user = %+v (err=%v)", u, err)
	}
}
