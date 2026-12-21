-- Stories progress, achievements, weekly quests, and 1v1 quiz duels.
CREATE TABLE IF NOT EXISTS user_stories (
    telegram_id INTEGER NOT NULL,
    story_id TEXT NOT NULL,
    score INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,
    completed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, story_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_achievements (
    telegram_id INTEGER NOT NULL,
    badge_id TEXT NOT NULL,
    unlocked_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, badge_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_weekly_quests (
    telegram_id INTEGER NOT NULL,
    week_key TEXT NOT NULL,
    quest_id TEXT NOT NULL,
    claimed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, week_key, quest_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS quiz_challenges (
    code TEXT PRIMARY KEY,
    creator_id INTEGER NOT NULL,
    level TEXT NOT NULL,
    question_ids_json TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (creator_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS quiz_challenge_entries (
    code TEXT NOT NULL,
    telegram_id INTEGER NOT NULL,
    first_name TEXT NOT NULL,
    score INTEGER NOT NULL,
    total INTEGER NOT NULL,
    submitted_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (code, telegram_id),
    FOREIGN KEY (code) REFERENCES quiz_challenges(code) ON DELETE CASCADE,
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);
