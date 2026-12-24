-- name: ListAllSchedules :many
SELECT id, bot_id, name, prompt, kind, cron_expr, run_at, timezone, skills, paused, completed, created_at, updated_at, prompt_by_bot, inherits_mark
FROM bot_schedules ORDER BY created_at, id;

-- name: ListBotSchedules :many
SELECT id, bot_id, name, prompt, kind, cron_expr, run_at, timezone, skills, paused, completed, created_at, updated_at, prompt_by_bot, inherits_mark
FROM bot_schedules WHERE bot_id = ? ORDER BY created_at, id;

-- name: GetBotSchedule :one
SELECT id, bot_id, name, prompt, kind, cron_expr, run_at, timezone, skills, paused, completed, created_at, updated_at, prompt_by_bot, inherits_mark
FROM bot_schedules WHERE bot_id = ? AND id = ?;

-- name: CountBotSchedules :one
SELECT COUNT(*) FROM bot_schedules WHERE bot_id = ?;

-- name: InsertSchedule :exec
INSERT INTO bot_schedules (id, bot_id, name, prompt, kind, cron_expr, run_at, timezone, skills, paused, completed, created_at, updated_at, prompt_by_bot, inherits_mark)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateScheduleWrite :execrows
-- One statement writes the content, the prompt when the change set it (prompt_changed = 1), and the provenance flags. A clear
-- clears both flags; a set raises one; a flag the change does not name keeps its stored value. Nothing is read first, so a
-- copy read before another change cannot write back a stale prompt or stale flags.
UPDATE bot_schedules SET
    name = sqlc.arg(name), kind = sqlc.arg(kind), cron_expr = sqlc.arg(cron_expr), run_at = sqlc.arg(run_at),
    timezone = sqlc.arg(timezone), skills = sqlc.arg(skills), completed = sqlc.arg(completed), updated_at = sqlc.arg(updated_at),
    prompt = CASE WHEN CAST(sqlc.arg(prompt_changed) AS INTEGER) = 1 THEN sqlc.arg(prompt) ELSE prompt END,
    prompt_by_bot = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_prompt_by_bot) AS INTEGER) = 1 THEN 1 ELSE prompt_by_bot END,
    inherits_mark = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_inherits_mark) AS INTEGER) = 1 THEN 1 ELSE inherits_mark END
WHERE bot_id = sqlc.arg(bot_id) AND id = sqlc.arg(id);

-- name: SetSchedulePausedState :execrows
-- Pausing and resuming write the paused flag, the updated time and the provenance flags, and never the prompt or the content.
UPDATE bot_schedules SET
    paused = sqlc.arg(paused), updated_at = sqlc.arg(updated_at),
    prompt_by_bot = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_prompt_by_bot) AS INTEGER) = 1 THEN 1 ELSE prompt_by_bot END,
    inherits_mark = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_inherits_mark) AS INTEGER) = 1 THEN 1 ELSE inherits_mark END
WHERE bot_id = sqlc.arg(bot_id) AND id = sqlc.arg(id);

-- name: SetScheduleFlags :execrows
-- Moves only the provenance flags, in one statement (see UpdateScheduleWrite).
UPDATE bot_schedules SET
    prompt_by_bot = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_prompt_by_bot) AS INTEGER) = 1 THEN 1 ELSE prompt_by_bot END,
    inherits_mark = CASE WHEN CAST(sqlc.arg(clear_flags) AS INTEGER) = 1 THEN 0
        WHEN CAST(sqlc.arg(set_inherits_mark) AS INTEGER) = 1 THEN 1 ELSE inherits_mark END
WHERE bot_id = sqlc.arg(bot_id) AND id = sqlc.arg(id);

-- name: DeleteSchedule :execrows
DELETE FROM bot_schedules WHERE bot_id = ? AND id = ?;

-- name: InsertExecution :exec
INSERT INTO bot_schedule_runs (id, schedule_id, bot_id, origin, status, started_at, finished_at, session_id, output, error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateExecution :execrows
UPDATE bot_schedule_runs SET origin = ?, status = ?, started_at = ?, finished_at = ?, session_id = ?, output = ?, error = ?
WHERE bot_id = ? AND id = ?;

-- name: GetBotExecution :one
SELECT id, schedule_id, bot_id, origin, status, started_at, finished_at, session_id, output, error
FROM bot_schedule_runs WHERE bot_id = ? AND id = ?;

-- name: ListBotExecutions :many
SELECT id, schedule_id, bot_id, origin, status, started_at, finished_at, session_id, output, error
FROM bot_schedule_runs WHERE bot_id = ? ORDER BY started_at DESC, id DESC LIMIT ?;

-- name: ListScheduleExecutions :many
SELECT id, schedule_id, bot_id, origin, status, started_at, finished_at, session_id, output, error
FROM bot_schedule_runs WHERE bot_id = ? AND schedule_id = ? ORDER BY started_at DESC, id DESC LIMIT ?;

-- name: FailInterruptedExecutions :execrows
UPDATE bot_schedule_runs SET status = 'failed', finished_at = ?, error = ? WHERE status = 'running';

-- name: SetScheduleCompleted :execrows
UPDATE bot_schedules SET completed = ? WHERE bot_id = ? AND id = ?;
