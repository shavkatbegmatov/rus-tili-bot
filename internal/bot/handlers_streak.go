package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const (
	// StreakFreezeCost is the XP price of one streak freeze (bot and Mini App).
	StreakFreezeCost = 100
	// MaxStreakFreezes is how many streak freezes a user may hold at once.
	MaxStreakFreezes = 2

	leaderboardTop = 10
)

var uzMonths = [...]string{"yanvar", "fevral", "mart", "aprel", "may", "iyun", "iyul", "avgust", "sentyabr", "oktyabr", "noyabr", "dekabr"}

// uzDate formats t's Tashkent date the Uzbek way, e.g. "14-dekabr".
func uzDate(t time.Time) string {
	t = t.In(db.TashkentTZ)
	return fmt.Sprintf("%d-%s", t.Day(), uzMonths[t.Month()-1])
}

// uzDateRange formats a range of Tashkent days, e.g. "14–20-dekabr" or "29-dekabr – 4-yanvar".
func uzDateRange(first, last time.Time) string {
	first, last = first.In(db.TashkentTZ), last.In(db.TashkentTZ)
	if first.Month() == last.Month() {
		return fmt.Sprintf("%d–%s", first.Day(), uzDate(last))
	}
	return uzDate(first) + " – " + uzDate(last)
}

// uzDuration formats a positive duration roughly, e.g. "2 kun 5 soat", "5 soat", "40 daqiqa".
func uzDuration(d time.Duration) string {
	days, hours := int(d.Hours())/24, int(d.Hours())%24
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%d kun %d soat", days, hours)
	case days > 0:
		return fmt.Sprintf("%d kun", days)
	case hours > 0:
		return fmt.Sprintf("%d soat", hours)
	default:
		return fmt.Sprintf("%d daqiqa", max(1, int(d.Minutes())))
	}
}

func rankMedal(rank int) string {
	switch rank {
	case 1:
		return "🥇"
	case 2:
		return "🥈"
	case 3:
		return "🥉"
	}
	return fmt.Sprintf("%d.", rank)
}

// sendLeaderboard shows the weekly leaderboard, or the all-time one when period is "all".
func (r *Router) sendLeaderboard(ctx context.Context, chatID, messageID int64, user db.User, period string) {
	now := time.Now()
	var text string
	var err error
	other := telegram.InlineKeyboardButton{Text: "🏆 Umumiy reyting", CallbackData: "lb:all"}
	if period == "all" {
		text, err = r.allTimeLeaderboardText(ctx, user, now)
		other = telegram.InlineKeyboardButton{Text: "📅 Haftalik reyting", CallbackData: "lb:week"}
	} else {
		text, err = r.weeklyLeaderboardText(ctx, user, now)
	}
	if err != nil {
		r.logger.Warn("leaderboard failed", "err", err)
		r.editOrSend(ctx, chatID, messageID, "Reytingni yuklashda xatolik yuz berdi.", r.backHomeMarkup())
		return
	}
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{
		{other, {Text: "🔥 Streak", CallbackData: "streak:menu"}},
		{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	}}
	r.editOrSend(ctx, chatID, messageID, text, markup)
}

func leaderboardLine(e db.LeaderboardEntry, user db.User) string {
	you := ""
	if e.TelegramID == user.TelegramID {
		you = " (Siz)"
	}
	return fmt.Sprintf("%s <b>%s</b>%s — %d XP · %s · 🔥%d\n",
		rankMedal(e.Rank), telegram.EscapeHTML(e.FirstName), you, e.XP, telegram.EscapeHTML(e.Level), e.StreakDays)
}

func (r *Router) weeklyLeaderboardText(ctx context.Context, user db.User, now time.Time) (string, error) {
	start := db.LocalWeekStart(now)
	next := start.AddDate(0, 0, 7)
	from, to := db.LocalDateString(start), db.LocalDateString(next)
	entries, err := r.store.GetWeeklyLeaderboard(ctx, from, to, leaderboardTop, now)
	if err != nil {
		return "", err
	}
	me, err := r.store.GetWeeklyRank(ctx, user.TelegramID, from, to)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "📅 <b>Haftalik reyting</b> · %s\n", uzDateRange(start, next.AddDate(0, 0, -1)))
	fmt.Fprintf(&sb, "Har dushanba 00:00 da hamma 0 XP dan boshlaydi. Hafta tugashiga: <b>%s</b>.\n\n", uzDuration(next.Sub(now)))
	if len(entries) == 0 {
		sb.WriteString("Bu hafta hali hech kim XP to‘plamadi — birinchi bo‘ling!\n")
	}
	for _, e := range entries {
		sb.WriteString(leaderboardLine(e, user))
	}
	if me.Rank > 0 {
		fmt.Fprintf(&sb, "\n📍 Siz: <b>#%d</b> · bu hafta <b>%d XP</b>", me.Rank, me.XP)
	} else {
		sb.WriteString("\n📍 Bu hafta hali XP to‘plamadingiz. Bitta mashq qiling — reytingga kirasiz!")
	}

	prevStart := start.AddDate(0, 0, -7)
	prev, err := r.store.GetWeeklyLeaderboard(ctx, db.LocalDateString(prevStart), from, 3, now)
	if err != nil {
		return "", err
	}
	if len(prev) > 0 {
		fmt.Fprintf(&sb, "\n\n🏅 <b>O‘tgan hafta g‘oliblari</b> (%s)\n", uzDateRange(prevStart, start.AddDate(0, 0, -1)))
		for _, e := range prev {
			fmt.Fprintf(&sb, "%s %s — %d XP\n", rankMedal(e.Rank), telegram.EscapeHTML(e.FirstName), e.XP)
		}
	}
	return sb.String(), nil
}

func (r *Router) allTimeLeaderboardText(ctx context.Context, user db.User, now time.Time) (string, error) {
	entries, err := r.store.GetLeaderboard(ctx, leaderboardTop, now)
	if err != nil {
		return "", err
	}
	rank, _ := r.store.GetUserRank(ctx, user.TelegramID)

	var sb strings.Builder
	sb.WriteString("🏆 <b>Umumiy reyting (Top 10)</b>\nBot ochilgandan beri to‘plangan jami XP.\n\n")
	if len(entries) == 0 {
		sb.WriteString("Hozircha ishtirokchilar yo‘q.\n")
	}
	for _, e := range entries {
		sb.WriteString(leaderboardLine(e, user))
	}
	fmt.Fprintf(&sb, "\n📍 Sizning o‘rningiz: <b>#%d</b> (%d XP)", rank, user.XP)
	return sb.String(), nil
}

// streakText is the streak screen: the current streak, freezes and how freezes work.
func streakText(user db.User, now time.Time) string {
	streak := user.CurrentStreak(now)
	var sb strings.Builder
	fmt.Fprintf(&sb, "🔥 <b>Streak: %d kun</b> (rekord: %d kun)\n", streak, user.LongestStreak)
	fmt.Fprintf(&sb, "🧊 Muzlatish: <b>%d / %d</b>\n⭐ XP: <b>%d</b>\n\n", user.StreakFreezes, MaxStreakFreezes, user.XP)

	switch at := user.FreezesAtRisk(now); {
	case user.LastActive == db.LocalDateString(now):
		sb.WriteString("✅ Bugun mashq qildingiz — streak davom etyapti.\n\n")
	case at > 0:
		fmt.Fprintf(&sb, "🧊 Mashq qilmagan kun(lar)ingizni muzlatish saqlab turibdi. Bugun mashq qilsangiz, streak davom etadi va <b>%d ta</b> muzlatish sarflanadi.\n\n", at)
	case streak > 0:
		fmt.Fprintf(&sb, "⏳ Bugun mashq qilsangiz, streak <b>%d kun</b> bo‘ladi.\n\n", streak+1)
	default:
		sb.WriteString("🌱 Bugun bitta mashq qiling — yangi streak boshlanadi.\n\n")
	}
	if used, err := time.ParseInLocation("2006-01-02", user.FreezeUsedDate, db.TashkentTZ); err == nil && now.Sub(used) < 8*24*time.Hour {
		fmt.Fprintf(&sb, "🧊 %s kuni muzlatish streakingizni saqlab qoldi.\n\n", uzDate(used))
	}

	sb.WriteString("<b>Qanday ishlaydi?</b>\n" +
		"• Streak — ketma-ket mashq qilingan kunlar soni (Toshkent vaqti bilan). Bir kun hech narsa qilmasangiz, streak noldan boshlanadi.\n" +
		"• 🧊 Muzlatish mashq qilinmagan kunni «yopadi»: keyingi safar mashq qilganingizda streak uzilmaydi. Har bir o‘tkazib yuborilgan kun uchun bitta muzlatish sarflanadi.\n")
	fmt.Fprintf(&sb, "• Narxi: <b>%d XP</b>, bir vaqtda ko‘pi bilan <b>%d ta</b>. XP umumiy hisobingizdan olinadi, haftalik reytingdagi XP kamaymaydi.", StreakFreezeCost, MaxStreakFreezes)
	return sb.String()
}

func streakMarkup(user db.User) *telegram.InlineKeyboardMarkup {
	var rows [][]telegram.InlineKeyboardButton
	if user.StreakFreezes < MaxStreakFreezes {
		rows = append(rows, []telegram.InlineKeyboardButton{{
			Text:         fmt.Sprintf("🧊 Muzlatish olish (%d XP)", StreakFreezeCost),
			CallbackData: fmt.Sprintf("streak:buy:%d", user.StreakFreezes),
		}})
	}
	rows = append(rows,
		[]telegram.InlineKeyboardButton{{Text: "📅 Haftalik reyting", CallbackData: "lb:week"}, {Text: "📊 Profil", CallbackData: "menu:profile"}},
		[]telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}},
	)
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (r *Router) sendStreak(ctx context.Context, chatID, messageID int64, user db.User) {
	r.editOrSend(ctx, chatID, messageID, streakText(user, time.Now()), streakMarkup(user))
}

// BuyStreakFreezeNoticeUz explains a refused streak-freeze purchase, or returns "" for other errors.
func BuyStreakFreezeNoticeUz(err error) string {
	switch {
	case errors.Is(err, db.ErrFreezeLimit):
		return fmt.Sprintf("Ko‘pi bilan %d ta muzlatish saqlanadi", MaxStreakFreezes)
	case errors.Is(err, db.ErrNotEnoughXP):
		return fmt.Sprintf("XP yetarli emas: muzlatish %d XP turadi", StreakFreezeCost)
	case errors.Is(err, db.ErrFreezeChanged):
		return "Muzlatishlar soni o‘zgardi, qayta urinib ko‘ring"
	}
	return ""
}

func (r *Router) handleStreakCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	if len(parts) >= 3 && parts[1] == "buy" {
		have, err := strconv.Atoi(parts[2])
		if err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
			return
		}
		updated, err := r.store.BuyStreakFreeze(ctx, user.TelegramID, have, StreakFreezeCost, MaxStreakFreezes)
		if err != nil {
			notice := BuyStreakFreezeNoticeUz(err)
			if notice == "" {
				r.logger.Warn("buy streak freeze failed", "err", err)
				notice = "Xatolik yuz berdi, birozdan so‘ng urinib ko‘ring"
			}
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, notice)
			if errors.Is(err, db.ErrFreezeChanged) {
				r.sendStreak(ctx, chatID, messageID, updated)
			}
			return
		}
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, fmt.Sprintf("🧊 Muzlatish olindi! (−%d XP)", StreakFreezeCost))
		r.sendStreak(ctx, chatID, messageID, updated)
		return
	}
	_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
	r.sendStreak(ctx, chatID, messageID, user)
}
