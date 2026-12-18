package db

import (
	"errors"
	"testing"
	"time"
)

func TestCurrentStreak(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, TashkentTZ)
	cases := []struct {
		name       string
		lastActive string
		freezes    int
		want       int
	}{
		{"active today", "2026-12-19", 0, 7},
		{"active yesterday", "2026-12-18", 0, 7},
		{"missed one day, no freeze", "2026-12-17", 0, 0},
		{"missed one day, one freeze", "2026-12-17", 1, 7},
		{"missed two days, one freeze", "2026-12-16", 1, 0},
		{"missed two days, two freezes", "2026-12-16", 2, 7},
		{"never active", "", 2, 0},
		{"future date", "2026-12-25", 2, 0},
	}
	for _, c := range cases {
		if got := CurrentStreak(7, c.lastActive, c.freezes, now); got != c.want {
			t.Errorf("%s: CurrentStreak = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestLocalWeekStart(t *testing.T) {
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, TashkentTZ)
	for _, now := range []time.Time{
		time.Date(2026, 12, 19, 10, 0, 0, 0, TashkentTZ),  // Saturday
		time.Date(2026, 12, 20, 23, 59, 0, 0, TashkentTZ), // Sunday night
		monday,
		time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC), // already Monday 01:00 in Tashkent
	} {
		if got := LocalWeekStart(now); !got.Equal(monday) {
			t.Errorf("LocalWeekStart(%v) = %v, want %v", now, got, monday)
		}
	}
	if got := LocalWeekStart(time.Date(2026, 12, 13, 23, 59, 0, 0, TashkentTZ)); !got.Equal(monday.AddDate(0, 0, -7)) {
		t.Errorf("Sunday belongs to the previous week, got %v", got)
	}
}

func TestStreakFreezes(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.UpsertUser(ctx, 1, "", "Test"); err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, TashkentTZ) }

	u, _ := store.AddXPAndUpdateStreak(ctx, 1, 150, 0, 0, day(1))
	u, _ = store.AddXPAndUpdateStreak(ctx, 1, 10, 0, 0, day(2))
	if u.StreakDays != 2 || u.XP != 160 {
		t.Fatalf("setup: %+v", u)
	}

	// Purchases: the seen count must match, XP must cover the cost, and there is a cap.
	if _, err := store.BuyStreakFreeze(ctx, 1, 1, 100, 2); !errors.Is(err, ErrFreezeChanged) {
		t.Fatalf("stale count: err=%v", err)
	}
	u, err = store.BuyStreakFreeze(ctx, 1, 0, 100, 2)
	if err != nil || u.StreakFreezes != 1 || u.XP != 60 {
		t.Fatalf("buy: %+v err=%v", u, err)
	}
	if _, err := store.BuyStreakFreeze(ctx, 1, 1, 100, 2); !errors.Is(err, ErrNotEnoughXP) {
		t.Fatalf("not enough XP: err=%v", err)
	}
	if _, err := store.BuyStreakFreeze(ctx, 1, 1, 10, 1); !errors.Is(err, ErrFreezeLimit) {
		t.Fatalf("limit: err=%v", err)
	}
	// Spending XP does not touch the XP earned that day (daily goal, weekly leaderboard).
	if act, _ := store.GetTodayActivity(ctx, 1, day(2)); act.XPEarned != 10 {
		t.Fatalf("daily XP changed by a purchase: %d", act.XPEarned)
	}

	// Day 3 missed, back on day 4: the freeze covers it and the streak goes on.
	u, _ = store.AddXPAndUpdateStreak(ctx, 1, 5, 0, 0, day(4))
	if u.StreakDays != 3 || u.StreakFreezes != 0 || u.FreezeUsedDate != "2026-12-03" {
		t.Fatalf("freeze not used: %+v", u)
	}

	// Two days missed with one freeze: the streak restarts and the freeze is kept.
	if u, err = store.BuyStreakFreeze(ctx, 1, 0, 10, 2); err != nil {
		t.Fatal(err)
	}
	u, _ = store.AddXPAndUpdateStreak(ctx, 1, 5, 0, 0, day(7))
	if u.StreakDays != 1 || u.StreakFreezes != 1 || u.LongestStreak != 3 {
		t.Fatalf("streak should restart and keep the freeze: %+v", u)
	}
}

func TestWeeklyLeaderboard(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	thisWeek := time.Date(2026, 12, 16, 12, 0, 0, 0, TashkentTZ) // Wednesday
	lastWeek := thisWeek.AddDate(0, 0, -7)
	for id, name := range map[int64]string{1: "Ali", 2: "Vali", 3: "Gani", 4: "Nodira"} {
		if _, err := store.UpsertUser(ctx, id, "", name); err != nil {
			t.Fatal(err)
		}
	}
	// Vali leads all-time thanks to last week, Ali leads this week; Nodira did nothing.
	_, _ = store.AddXPAndUpdateStreak(ctx, 2, 500, 0, 0, lastWeek)
	_, _ = store.AddXPAndUpdateStreak(ctx, 2, 30, 0, 0, thisWeek)
	_, _ = store.AddXPAndUpdateStreak(ctx, 1, 50, 0, 0, thisWeek)
	_, _ = store.AddXPAndUpdateStreak(ctx, 1, 40, 0, 0, thisWeek.AddDate(0, 0, 1))
	_, _ = store.AddXPAndUpdateStreak(ctx, 3, 10, 0, 0, lastWeek)

	from := LocalDateString(LocalWeekStart(thisWeek))
	to := LocalDateString(LocalWeekStart(thisWeek).AddDate(0, 0, 7))
	now := thisWeek.AddDate(0, 0, 1)
	top, err := store.GetWeeklyLeaderboard(ctx, from, to, 10, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 || top[0].FirstName != "Ali" || top[0].XP != 90 || top[0].Rank != 1 || top[0].StreakDays != 2 ||
		top[1].FirstName != "Vali" || top[1].XP != 30 || top[1].Rank != 2 {
		t.Fatalf("weekly top: %+v", top)
	}
	if wr, _ := store.GetWeeklyRank(ctx, 2, from, to); wr.Rank != 2 || wr.XP != 30 {
		t.Fatalf("Vali weekly rank: %+v", wr)
	}
	if wr, _ := store.GetWeeklyRank(ctx, 4, from, to); wr.Rank != 0 || wr.XP != 0 {
		t.Fatalf("inactive user must have no weekly rank: %+v", wr)
	}

	prevFrom := LocalDateString(LocalWeekStart(lastWeek))
	prev, _ := store.GetWeeklyLeaderboard(ctx, prevFrom, from, 3, now)
	if len(prev) != 2 || prev[0].FirstName != "Vali" || prev[1].FirstName != "Gani" {
		t.Fatalf("last week top: %+v", prev)
	}
	// Gani's streak is long gone; the leaderboard shows it as 0.
	if prev[1].StreakDays != 0 {
		t.Fatalf("broken streak shown as %d", prev[1].StreakDays)
	}

	all, _ := store.GetLeaderboard(ctx, 10, now)
	if all[0].FirstName != "Vali" || all[0].XP != 530 {
		t.Fatalf("all-time top: %+v", all[0])
	}
}
