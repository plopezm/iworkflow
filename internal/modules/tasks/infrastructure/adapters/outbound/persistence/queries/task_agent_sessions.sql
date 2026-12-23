-- name: UpsertTaskAgentSession :exec
INSERT INTO task_agent_sessions (task_id, session_id, updated_at)
VALUES (sqlc.arg(task_id), sqlc.arg(session_id), sqlc.arg(updated_at))
ON CONFLICT (task_id) DO UPDATE SET session_id = excluded.session_id, updated_at = excluded.updated_at;

-- name: GetTaskAgentSession :one
SELECT session_id FROM task_agent_sessions WHERE task_id = sqlc.arg(task_id);

-- name: DeleteTaskAgentSession :exec
DELETE FROM task_agent_sessions WHERE task_id = sqlc.arg(task_id);
