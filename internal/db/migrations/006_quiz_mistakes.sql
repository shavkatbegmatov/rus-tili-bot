-- Quiz mistake review: tracks daily/placement quiz questions answered wrong so learners
-- can re-test their mistakes. needs_review is set on a wrong answer and cleared on a right one.
CREATE TABLE IF NOT EXISTS user_quiz_mistakes (
    telegram_id INTEGER NOT NULL,
    question_id TEXT NOT NULL,
    wrong_count INTEGER NOT NULL DEFAULT 1,
    needs_review INTEGER NOT NULL DEFAULT 1,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, question_id),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);
