-- +goose Up
ALTER TABLE tasks ADD COLUMN view_mode TEXT NOT NULL DEFAULT 'chat';

-- +goose Down
ALTER TABLE tasks DROP COLUMN view_mode;
