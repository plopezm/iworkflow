-- +goose Up
-- The claude session that the main agent of each task runs; the btw questions fork it. One row per task: a new session
-- replaces the stored one. The row leaves with its task.
CREATE TABLE task_agent_sessions (
    task_id TEXT PRIMARY KEY NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE task_agent_sessions;
