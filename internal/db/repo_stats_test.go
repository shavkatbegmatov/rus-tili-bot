package db

import (
	"testing"
	"time"
)

func TestGetBotStats(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()
	ctx := t.Context()

	now := time.Date(2026, 12, 18, 14, 0, 0, 0, TashkentTZ)
	dayStart := LocalDayStart(now)
	daysAgo := func(n int) time.Time { return dayStart.AddDate(0, 0, -n).Add(12 * time.Hour) } // local noon
	date := func(n int) string { return LocalDateString(daysAgo(n)) }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := store.sql.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	activity := func(id int64, day string, xp, words, quizzes, ai int) {
		t.Helper()
		exec(`INSERT INTO daily_activity (telegram_id, activity_date, xp_earned, words_reviewed, quizzes_completed, ai_requests)
		      VALUES (?, ?, ?, ?, ?, ?)`, id, day, xp, words, quizzes, ai)
	}
	for id := int64(1); id <= 6; id++ {
		if _, err := store.UpsertUser(ctx, id, "", "User"); err != nil {
			t.Fatal(err)
		}
	}
	old := daysAgo(60)
	setTimes(t, store, 1, dayStart.Add(time.Hour), now) // joined today, here today
	setTimes(t, store, 2, daysAgo(3), old)
	setTimes(t, store, 3, daysAgo(10), old)
	setTimes(t, store, 4, daysAgo(20), old)
	setTimes(t, store, 5, daysAgo(40), old)
	setTimes(t, store, 6, daysAgo(15), old)

	exec(`UPDATE users SET streak_days = 3, last_active_date = ?, last_reminder_date = ? WHERE telegram_id = 1`, date(0), date(0))
	exec(`UPDATE users SET streak_days = 8, last_active_date = ? WHERE telegram_id = 2`, date(1))
	exec(`UPDATE users SET streak_days = 9, last_active_date = ? WHERE telegram_id = 3`, date(5)) // streak already broken
	exec(`UPDATE users SET level = 'A2', placement_done = 1, reminder_hour = -1 WHERE telegram_id = 5`)
	exec(`UPDATE users SET level = 'B1', bot_blocked = 1 WHERE telegram_id = 6`)

	activity(1, date(0), 10, 2, 0, 0)
	activity(1, date(3), 5, 0, 1, 0)
	activity(2, date(0), 0, 0, 0, 40) // used up the AI limit
	activity(3, date(9), 7, 0, 0, 0)  // came back the day after joining
	activity(4, date(15), 7, 0, 0, 0) // came back on day 5
	activity(5, date(0), 0, 0, 0, 0)  // refunded AI request: not activity

	exec(`INSERT INTO user_lessons (telegram_id, lesson_id, completed_at) VALUES (2, 'a1_01', ?)`, sqlTimestamp(dayStart.Add(2*time.Hour)))
	exec(`INSERT INTO user_lessons (telegram_id, lesson_id, completed_at) VALUES (1, 'a1_01', ?)`, sqlTimestamp(daysAgo(3)))
	exec(`INSERT INTO user_lessons (telegram_id, lesson_id, completed_at) VALUES (3, 'a1_01', ?)`, sqlTimestamp(daysAgo(10)))

	st, err := store.GetBotStats(ctx, now, 40)
	if err != nil {
		t.Fatalf("GetBotStats: %v", err)
	}
	want := BotStats{
		Users: 6, NewToday: 1, NewWeek: 2, SeenToday: 1,
		ActiveToday: 2, ActiveWeek: 2, ActiveMonth: 4, Streak3: 2, Streak7: 1,
		XPToday: 10, XPWeek: 15, LessonsToday: 1, LessonsWeek: 2,
		WordsToday: 2, WordsWeek: 2, QuizzesToday: 0, QuizzesWeek: 1,
		AIToday: 40, AIWeek: 40, AILimitHitToday: 1,
		LevelA1: 4, LevelA2: 1, LevelB1: 1, PlacementDone: 1,
		RemindersOn: 4, RemindersOff: 1, BotBlocked: 1, RemindedToday: 1,
		NextDayCohort: 4, NextDayBack: 1, FirstWeekCohort: 3, FirstWeekBack: 2,
	}
	if st != want {
		t.Fatalf("stats mismatch:\n got  %+v\n want %+v", st, want)
	}

	// An empty database gives zeros, not errors.
	empty, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if st, err := empty.GetBotStats(ctx, now, 40); err != nil || st != (BotStats{}) {
		t.Fatalf("empty stats = %+v (err=%v)", st, err)
	}
}
