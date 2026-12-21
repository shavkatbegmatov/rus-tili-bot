package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"rus_tili_bot/internal/db"
	"rus_tili_bot/internal/telegram"
)

const (
	// Users who have not studied (or joined) for a week stop getting reminders until they come back.
	reminderActiveWithin = 7 * 24 * time.Hour
	// Users who used the bot or the Mini App within this time are studying right now.
	reminderQuietFor = time.Hour
	reminderBatch    = 100
	// Telegram allows about 30 messages a second across all chats; stay well below that.
	reminderSendGap = 40 * time.Millisecond
	reminderMaxWait = 30 * time.Second
)

// reminderHourChoices are the Tashkent hours offered in the reminder settings.
var reminderHourChoices = []int{7, 9, 12, 18, 19, 20, 21, 22}

// ReminderRun counts what one reminder run did.
type ReminderRun struct {
	Sent, Blocked, Failed int
}

// StartReminders runs RunReminders in the background; Wait also waits for it to stop.
func (r *Router) StartReminders(ctx context.Context) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.RunReminders(ctx)
	}()
}

// RunReminders sends daily study reminders until ctx is cancelled. It checks once a minute, so
// reminders go out early in each hour, and a restart within the hour sends what is still due.
func (r *Router) RunReminders(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			r.SendDueReminders(ctx, now)
			r.SendWeeklyDigests(ctx, now)
		}
	}
}

// SendDueReminders sends the reminders due at now's Tashkent hour.
func (r *Router) SendDueReminders(ctx context.Context, now time.Time) ReminderRun {
	var run ReminderRun
	hour := now.In(db.TashkentTZ).Hour()
	for ctx.Err() == nil {
		candidates, err := r.store.ReminderCandidates(ctx, db.ReminderQuery{
			Now:          now,
			Hour:         hour,
			ActiveWithin: reminderActiveWithin,
			QuietFor:     reminderQuietFor,
			Limit:        reminderBatch,
		})
		if err != nil {
			if ctx.Err() == nil { // not a failure when shutting down
				r.logger.Error("reminder candidates failed", "err", err)
			}
			break
		}
		for _, c := range candidates {
			// Claimed users leave the candidate list, so this loop always ends.
			claimed, err := r.store.ClaimReminder(ctx, c.TelegramID, now)
			if err != nil {
				if ctx.Err() == nil {
					r.logger.Error("claim reminder failed", "err", err)
				}
				r.logReminderRun(hour, run)
				return run
			}
			if !claimed {
				continue
			}
			text, markup := r.reminderMessage(c, now)
			switch err := r.sendReminder(ctx, c.TelegramID, text, markup); {
			case err == nil:
				run.Sent++
			case telegram.IsUnreachable(err):
				run.Blocked++
				if err := r.store.SetBotBlocked(ctx, c.TelegramID, true); err != nil {
					r.logger.Warn("mark bot blocked failed", "err", err)
				}
			default:
				run.Failed++
				r.logger.Warn("reminder send failed", "err", err)
			}
			if !sleepCtx(ctx, reminderSendGap) {
				break
			}
		}
		if len(candidates) < reminderBatch {
			break
		}
	}
	r.logReminderRun(hour, run)
	return run
}

func (r *Router) logReminderRun(hour int, run ReminderRun) {
	if run.Sent+run.Blocked+run.Failed > 0 {
		r.logger.Info("reminders sent", "hour", hour, "sent", run.Sent, "blocked", run.Blocked, "failed", run.Failed)
	}
}

// sendReminder sends one reminder, waiting once if Telegram asks to slow down.
func (r *Router) sendReminder(ctx context.Context, chatID int64, text string, markup *telegram.InlineKeyboardMarkup) error {
	_, err := r.tg.SendMessage(ctx, chatID, text, markup)
	if wait, ok := telegram.RetryAfter(err); ok {
		if !sleepCtx(ctx, min(wait, reminderMaxWait)) {
			return ctx.Err()
		}
		_, err = r.tg.SendMessage(ctx, chatID, text, markup)
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// reminderMessage builds the reminder text and buttons for one user.
func (r *Router) reminderMessage(c db.ReminderCandidate, now time.Time) (string, *telegram.InlineKeyboardMarkup) {
	today := db.LocalDateString(now)
	yesterday := db.LocalDateString(db.LocalDayStart(now).AddDate(0, 0, -1))

	var sb strings.Builder
	fmt.Fprintf(&sb, "🔔 <b>%s, bugungi mashg‘ulot vaqti keldi!</b>\n\n", telegram.EscapeHTML(c.FirstName))
	switch {
	case c.LastActive == today:
		fmt.Fprintf(&sb, "⭐ Bugun: <b>%d / %d XP</b> — maqsadgacha <b>%d XP</b> qoldi.\n",
			c.XPToday, c.DailyGoalXP, c.DailyGoalXP-c.XPToday)
	case c.LastActive == yesterday && c.StreakDays > 0:
		fmt.Fprintf(&sb, "🔥 Streak: <b>%d kun</b>. Bugun bitta mashq qilsangiz, <b>%d kun</b> bo‘ladi!\n",
			c.StreakDays, c.StreakDays+1)
	case db.CurrentStreak(c.StreakDays, c.LastActive, c.Freezes, now) > 0:
		fmt.Fprintf(&sb, "🧊 Muzlatish <b>%d kunlik</b> streakingizni saqlab turibdi. Bugun mashq qilsangiz, streak davom etadi!\n",
			c.StreakDays)
	default:
		sb.WriteString("🌱 Bugun 5 daqiqa ajrating — yangi streak bitta mashqdan boshlanadi.\n")
	}
	if c.DueCards > 0 {
		fmt.Fprintf(&sb, "🃏 <b>%d ta</b> so‘z takrorlashni kutmoqda.\n", c.DueCards)
	}

	first := telegram.InlineKeyboardButton{Text: "📚 Darslar", CallbackData: "menu:lessons"}
	if c.DueCards > 0 {
		first = telegram.InlineKeyboardButton{Text: fmt.Sprintf("🃏 So‘zlarni takrorlash (%d)", c.DueCards), CallbackData: "menu:words"}
	}
	rows := [][]telegram.InlineKeyboardButton{
		{first, {Text: "🎯 Kunlik test", CallbackData: "menu:quiz"}},
	}
	if r.webAppURL != "" {
		rows = append(rows, []telegram.InlineKeyboardButton{
			{Text: "🚀 Ilovani ochish", WebApp: &telegram.WebAppInfo{URL: r.webAppURL}},
		})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "⏰ Eslatma vaqti", CallbackData: "rem:menu"}})
	return sb.String(), &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func formatReminderHour(hour int) string {
	if hour < 0 || hour > 23 {
		return "o‘chiq"
	}
	return fmt.Sprintf("%02d:00", hour)
}

// sendReminderSettings shows the reminder time picker.
func (r *Router) sendReminderSettings(ctx context.Context, chatID, messageID int64, user db.User) {
	status := "<b>o‘chirilgan</b>"
	if user.ReminderHour >= 0 {
		status = fmt.Sprintf("har kuni <b>%s</b> da (Toshkent vaqti)", formatReminderHour(user.ReminderHour))
	}
	text := "⏰ <b>Kunlik eslatma</b>\n\n" +
		"Hozir: " + status + "\n\n" +
		"Kunlik XP maqsadingiz bajarilmagan kunlari bot shu vaqtda eslatib qo‘yadi. " +
		"Maqsad bajarilgan bo‘lsa, eslatma kelmaydi.\n" +
		"Bir hafta mashq qilmasangiz, eslatmalar to‘xtaydi va qaytib mashq qilganingizda yana boshlanadi.\n\n" +
		"Vaqtni tanlang:"

	var rows [][]telegram.InlineKeyboardButton
	var row []telegram.InlineKeyboardButton
	for _, h := range reminderHourChoices {
		label := formatReminderHour(h)
		if h == user.ReminderHour {
			label = "✅ " + label
		}
		row = append(row, telegram.InlineKeyboardButton{Text: label, CallbackData: fmt.Sprintf("rem:set:%d", h)})
		if len(row) == 4 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	if user.ReminderHour >= 0 {
		rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🔕 Eslatmani o‘chirish", CallbackData: "rem:off"}})
	}
	rows = append(rows, []telegram.InlineKeyboardButton{{Text: "🏠 Bosh menyu", CallbackData: "menu:home"}})
	r.editOrSend(ctx, chatID, messageID, text, &telegram.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (r *Router) handleReminderCallback(ctx context.Context, cb *telegram.CallbackQuery, chatID, messageID int64, user db.User, parts []string) {
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	switch action {
	case "set":
		hour := -2
		if len(parts) > 2 {
			if h, err := strconv.Atoi(parts[2]); err == nil {
				hour = h
			}
		}
		if hour < 0 || hour > 23 {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Noto‘g‘ri vaqt")
			return
		}
		if err := r.store.SetReminderHour(ctx, user.TelegramID, hour); err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
			return
		}
		user.ReminderHour = hour
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "✅ Eslatma "+formatReminderHour(hour)+" ga o‘rnatildi")
	case "off":
		if err := r.store.SetReminderHour(ctx, user.TelegramID, db.ReminderOff); err != nil {
			_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "Xatolik yuz berdi")
			return
		}
		user.ReminderHour = db.ReminderOff
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "🔕 Eslatmalar o‘chirildi")
	default:
		_ = r.tg.AnswerCallbackQuery(ctx, cb.ID, "")
	}
	r.sendReminderSettings(ctx, chatID, messageID, user)
}
