-- +goose Up
-- The btw questions of a task and their answers. seq orders them (newest first) even when two share an instant;
-- id is the stable identifier shown to the user. Rows leave with their task: deleting a task cascades here.
CREATE TABLE task_btw_questions (
    seq INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    id TEXT NOT NULL UNIQUE,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    question TEXT NOT NULL,
    answer TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('streaming', 'done', 'failed')),
    error TEXT,
    asked_at TIMESTAMP NOT NULL,
    ended_at TIMESTAMP
);

CREATE INDEX task_btw_questions_task_id_seq_idx ON task_btw_questions (task_id, seq);

-- +goose Down
DROP TABLE task_btw_questions;
