-- +goose Up
-- When the result of a finished remote task started to await its copy on the master (S10), in the timestamp format the
-- other tasks columns use. NULL (every existing row, and every task whose result is not pending) means nothing is pending.
-- Its meaning and the rule for clearing it are stated on models.Task.AwaitsResultSync (domain/models/task.go).
ALTER TABLE tasks ADD COLUMN result_pending_since TEXT NULL;

-- +goose Down
ALTER TABLE tasks DROP COLUMN result_pending_since;
