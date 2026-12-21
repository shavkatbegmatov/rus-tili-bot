-- Verb trainer sessions and per-drill stats (mirrors case_sessions / user_case_items).
CREATE TABLE IF NOT EXISTS verb_sessions (
    telegram_id INTEGER PRIMARY KEY,
    payload_json TEXT NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_verb_items (
    telegram_id INTEGER NOT NULL,
    item_id TEXT NOT NULL,
    correct INTEGER NOT NULL DEFAULT 0,
    wrong INTEGER NOT NULL DEFAULT 0,
    needs_review INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, item_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

-- Personal SRS words added manually or from AI translation replies.
CREATE TABLE IF NOT EXISTS user_custom_words (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    telegram_id INTEGER NOT NULL,
    word_id TEXT NOT NULL UNIQUE,
    ru TEXT NOT NULL,
    uz TEXT NOT NULL,
    example_ru TEXT NOT NULL DEFAULT '',
    example_uz TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_user_custom_words_tg ON user_custom_words (telegram_id);
