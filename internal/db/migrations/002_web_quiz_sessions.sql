-- Mini App quizzes issued by the server; a submission is graded only against
-- the questions stored here, and the row is consumed on submit.
CREATE TABLE IF NOT EXISTS web_quiz_sessions (
    telegram_id INTEGER NOT NULL,
    quiz_type TEXT NOT NULL,
    question_ids_json TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (telegram_id, quiz_type),
    FOREIGN KEY (telegram_id) REFERENCES users(telegram_id) ON DELETE CASCADE
);
