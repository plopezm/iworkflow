-- +goose Up
-- Who a schedule's prompt is from, and whether its runs start with the web mark. prompt_by_bot is 1 when the bot wrote the
-- prompt through cronjob_manage: its text never seeds the addresses the run may fetch. inherits_mark is 1 when the bot made
-- or changed the schedule (or ran it now) after its conversation read web content: every run of it then starts marked.
-- Existing schedules keep both at 0, which is what they did before: their prompts were the user's.
ALTER TABLE bot_schedules ADD COLUMN prompt_by_bot INTEGER NOT NULL DEFAULT 0 CHECK (prompt_by_bot IN (0, 1));
ALTER TABLE bot_schedules ADD COLUMN inherits_mark INTEGER NOT NULL DEFAULT 0 CHECK (inherits_mark IN (0, 1));

-- +goose Down
ALTER TABLE bot_schedules DROP COLUMN inherits_mark;
ALTER TABLE bot_schedules DROP COLUMN prompt_by_bot;
