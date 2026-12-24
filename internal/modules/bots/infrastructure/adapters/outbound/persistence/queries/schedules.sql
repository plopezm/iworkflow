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

-- name: UpdateSchedule :execrows
-- The provenance flags are not written here: a copy read before another change would write back a stale mark. They move
-- only through the statements below, which name the flag they change.
UPDATE bot_schedules SET name = ?, prompt = ?, kind = ?, cron_expr = ?, run_at = ?, timezone = ?, skills = ?, paused = ?,
    completed = ?, updated_at = ?
WHERE bot_id = ? AND id = ?;

-- name: ClearScheduleProvenance :execrows
UPDATE bot_schedules SET prompt_by_bot = 0, inherits_mark = 0 WHERE bot_id = ? AND id = ?;

-- name: SetSchedulePromptByBot :execrows
UPDATE bot_schedules SET prompt_by_bot = 1 WHERE bot_id = ? AND id = ?;

-- name: SetScheduleInheritsMark :execrows
UPDATE bot_schedules SET inherits_mark = 1 WHERE bot_id = ? AND id = ?;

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
