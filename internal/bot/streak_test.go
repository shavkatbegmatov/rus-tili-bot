package bot

import (
	"strings"
	"testing"
	"time"

	"rus_tili_bot/internal/db"
)

func TestUzDates(t *testing.T) {
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 12, 0, 0, 0, db.TashkentTZ) }
	if got := uzDateRange(d(12, 14), d(12, 20)); got != "14–20-dekabr" {
		t.Errorf("same month: %q", got)
	}
	if got := uzDateRange(d(12, 28), time.Date(2027, 1, 3, 0, 0, 0, 0, db.TashkentTZ)); got != "28-dekabr – 3-yanvar" {
		t.Errorf("two months: %q", got)
	}
	for dur, want := range map[time.Duration]string{
		53 * time.Hour:   "2 kun 5 soat",
		48 * time.Hour:   "2 kun",
		5 * time.Hour:    "5 soat",
		40 * time.Minute: "40 daqiqa",
		10 * time.Second: "1 daqiqa",
	} {
		if got := uzDuration(dur); got != want {
			t.Errorf("uzDuration(%v) = %q, want %q", dur, got, want)
		}
	}
}

func TestLeaderboardAndStreakFreeze(t *testing.T) {
	f := newGuardFixture(t)
	ctx := t.Context()
	f.command(t, "/start")
	if _, err := f.store.AddXPAndUpdateStreak(ctx, f.user.ID, 250, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Someone who only earned XP last week is on the all-time board but not this week's.
	if _, err := f.store.UpsertUser(ctx, 777, "", "Vali"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.AddXPAndUpdateStreak(ctx, 777, 900, 0, 0, time.Now().AddDate(0, 0, -7)); err != nil {
		t.Fatal(err)
	}

	f.reset()
	f.command(t, "/leaderboard")
	week := f.sent()
	for _, want := range []string{"Haftalik reyting", "<b>Test</b> (Siz) — 250 XP", "Siz: <b>#1</b> · bu hafta <b>250 XP</b>", "O‘tgan hafta g‘oliblari", "🥇 Vali — 900 XP"} {
		if !strings.Contains(week, want) {
			t.Fatalf("weekly leaderboard missing %q:\n%s", want, week)
		}
	}
	if strings.Contains(strings.Split(week, "O‘tgan hafta")[0], "Vali") {
		t.Fatalf("last week's XP counted this week:\n%s", week)
	}

	f.reset()
	f.callback(t, "lb:all")
	if all := f.sent(); !strings.Contains(all, "Umumiy reyting") || !strings.Contains(all, "🥇 <b>Vali</b> — 900 XP") {
		t.Fatalf("all-time leaderboard:\n%s", all)
	}

	f.reset()
	f.command(t, "/streak")
	if s := f.sent(); !strings.Contains(s, "Streak: 1 kun") || !strings.Contains(s, "Muzlatish: <b>0 / 2</b>") {
		t.Fatalf("streak screen:\n%s", s)
	}

	user := func() db.User {
		u, err := f.store.GetUser(ctx, f.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	f.reset()
	f.callback(t, "streak:buy:0")
	if u := user(); u.StreakFreezes != 1 || u.XP != 150 {
		t.Fatalf("after buying: freezes=%d xp=%d", u.StreakFreezes, u.XP)
	}
	if !strings.Contains(f.sent(), "Muzlatish olindi") {
		t.Fatalf("purchase not confirmed:\n%s", f.sent())
	}
	// The same button pressed twice buys once.
	f.callback(t, "streak:buy:0")
	if u := user(); u.StreakFreezes != 1 || u.XP != 150 {
		t.Fatalf("double tap bought twice: freezes=%d xp=%d", u.StreakFreezes, u.XP)
	}
	f.callback(t, "streak:buy:1")
	f.reset()
	f.callback(t, "streak:buy:2")
	if u := user(); u.StreakFreezes != MaxStreakFreezes || u.XP != 50 {
		t.Fatalf("over the limit: freezes=%d xp=%d", u.StreakFreezes, u.XP)
	}
	if !strings.Contains(f.sent(), "Ko‘pi bilan 2 ta") {
		t.Fatalf("limit not explained:\n%s", f.sent())
	}

	f.reset()
	f.command(t, "/profile")
	if p := f.sent(); !strings.Contains(p, "Streak muzlatish: <b>2 / 2</b>") {
		t.Fatalf("profile lacks freezes:\n%s", p)
	}
}

func TestReminderMentionsFreeze(t *testing.T) {
	f := newGuardFixture(t)
	now := time.Date(2026, 12, 19, 20, 0, 0, 0, db.TashkentTZ)
	c := db.ReminderCandidate{FirstName: "Test", StreakDays: 9, LastActive: "2026-12-17", Freezes: 1, DailyGoalXP: 50}
	text, _ := f.router.reminderMessage(c, now)
	if !strings.Contains(text, "Muzlatish <b>9 kunlik</b> streakingizni saqlab turibdi") {
		t.Fatalf("freeze not mentioned:\n%s", text)
	}
	c.Freezes = 0
	if text, _ = f.router.reminderMessage(c, now); !strings.Contains(text, "yangi streak") {
		t.Fatalf("lost streak:\n%s", text)
	}
}
