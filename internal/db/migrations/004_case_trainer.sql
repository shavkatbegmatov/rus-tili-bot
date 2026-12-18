-- Case trainer (bot). case_sessions holds the drill set a user is answering right now (one per
-- user, separate from the daily quiz). user_case_items counts answers per drill; needs_review is
-- set by a wrong answer and cleared by the next right one, and drives "practise my mistakes".
CREATE TABLE IF NOT EXISTS case_sessions (
    telegram_id INTEGER PRIMARY KEY,
    payload_json TEXT NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS user_case_items (
    telegram_id INTEGER NOT NULL,
    item_id TEXT NOT NULL,
    correct INTEGER NOT NULL DEFAULT 0,
    wrong INTEGER NOT NULL DEFAULT 0,
    needs_review INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, item_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);
