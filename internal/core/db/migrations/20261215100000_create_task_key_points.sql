-- +goose Up
-- Key points of what a task did, written by the agent when the task finishes. The work summaries use them instead of
-- asking the agent again. One row per task: a later finish replaces the points. Deleting the task deletes them.
CREATE TABLE task_key_points (
    task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    points TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE task_key_points;
