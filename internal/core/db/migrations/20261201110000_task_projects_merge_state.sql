-- +goose Up
-- Merge state of each additional project of a task: whether its branch was integrated, and the commit range it had then.
ALTER TABLE task_projects ADD COLUMN merged INTEGER NOT NULL DEFAULT 0;
ALTER TABLE task_projects ADD COLUMN base_sha TEXT;
ALTER TABLE task_projects ADD COLUMN head_sha TEXT;

-- +goose Down
ALTER TABLE task_projects DROP COLUMN head_sha;
ALTER TABLE task_projects DROP COLUMN base_sha;
ALTER TABLE task_projects DROP COLUMN merged;
