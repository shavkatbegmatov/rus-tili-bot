-- Streak freezes. streak_freezes is how many the user holds (bought with XP); one is spent for
-- each fully missed day when the user comes back, so the streak continues. freeze_used_date is
-- the last missed Tashkent day (YYYY-MM-DD) a freeze covered, shown to the user.
ALTER TABLE users ADD COLUMN streak_freezes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN freeze_used_date TEXT NOT NULL DEFAULT '';
