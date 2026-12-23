-- +goose Up
-- The irelay node a task runs on. NULL (every existing row) means this PC. No foreign key: a node may be removed while
-- the task that names it is still in backlog, and the use cases refuse a node that is not enabled.
ALTER TABLE tasks ADD COLUMN node_id TEXT NULL;

-- +goose Down
ALTER TABLE tasks DROP COLUMN node_id;
