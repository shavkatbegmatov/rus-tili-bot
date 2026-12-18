-- Daily study reminders. reminder_hour is the Tashkent hour (0-23) the reminder is sent at,
-- or -1 when the user turned reminders off. last_reminder_date (YYYY-MM-DD, Tashkent) makes
-- sure one user gets at most one reminder a day; bot_blocked is set when Telegram refuses
-- to deliver (the user blocked the bot) and cleared when the user writes to the bot again.
ALTER TABLE users ADD COLUMN reminder_hour INTEGER NOT NULL DEFAULT 20;
ALTER TABLE users ADD COLUMN last_reminder_date TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN bot_blocked INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_users_reminder_hour ON users (reminder_hour);
-- Admin statistics count activity per day across all users.
CREATE INDEX IF NOT EXISTS idx_daily_activity_date ON daily_activity (activity_date);
