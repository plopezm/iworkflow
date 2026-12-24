-- +goose Up
-- Schedules of the bots: a prompt that runs by itself, once or on a cron expression, with the skills attached to it.
-- `cron_expr` holds the five fields of a recurring schedule; `run_at` the instant of a one-shot one (UTC, fixed format).
-- `timezone` is the IANA zone the expression is read in. `paused` and `completed` are the two stop states. Deleting the
-- bot deletes its schedules and their history.
CREATE TABLE bot_schedules (
    id TEXT PRIMARY KEY,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    prompt TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('recurring', 'once')),
    cron_expr TEXT NOT NULL DEFAULT '',
    run_at TEXT NOT NULL DEFAULT '',
    timezone TEXT NOT NULL,
    skills TEXT NOT NULL DEFAULT '[]',
    paused INTEGER NOT NULL DEFAULT 0,
    completed INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_bot_schedules_bot ON bot_schedules(bot_id, created_at);

-- The history of the runs of a schedule: who started it (scheduled or manual), how it ended and what it produced. A run
-- still `running` when the process starts again was interrupted, and is marked failed then. `session_id` links the run
-- to its messages in the bot's file.
CREATE TABLE bot_schedule_runs (
    id TEXT PRIMARY KEY,
    schedule_id TEXT NOT NULL REFERENCES bot_schedules(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    origin TEXT NOT NULL CHECK (origin IN ('scheduled', 'manual')),
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'stopped', 'skipped')),
    started_at TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    output TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_bot_schedule_runs_schedule ON bot_schedule_runs(schedule_id, started_at);
CREATE INDEX idx_bot_schedule_runs_bot ON bot_schedule_runs(bot_id, started_at);

-- In-app notifications a bot sent with the notify tool. They are only listed for the bot that sent them.
CREATE TABLE bot_notifications (
    id TEXT PRIMARY KEY,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_bot_notifications_bot ON bot_notifications(bot_id, created_at);

-- +goose Down
DROP TABLE bot_notifications;
DROP TABLE bot_schedule_runs;
DROP TABLE bot_schedules;
