-- +goose Up
-- When the result of a finished remote task started to await its copy on the master (S10), in the timestamp format the
-- other tasks columns use. NULL (every existing row, and every task whose result is not pending) means nothing is pending.
-- The mark is cleared when the task leaves review, so it never outlives the state it describes.
ALTER TABLE tasks ADD COLUMN result_pending_since TEXT NULL;

-- +goose Down
ALTER TABLE tasks DROP COLUMN result_pending_since;
