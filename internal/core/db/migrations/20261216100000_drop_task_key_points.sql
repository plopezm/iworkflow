-- +goose Up
-- The work summaries no longer ask the task agents for key points: an agent describes each task when the summary is
-- generated, so nothing is stored per task any more.
DROP TABLE task_key_points;

-- +goose Down
CREATE TABLE task_key_points (
    task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    points TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
