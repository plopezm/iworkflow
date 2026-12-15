-- name: UpsertKeyPoints :exec
INSERT INTO task_key_points (task_id, points, updated_at)
VALUES (sqlc.arg(task_id), sqlc.arg(points), sqlc.arg(updated_at))
ON CONFLICT (task_id) DO UPDATE SET points = excluded.points, updated_at = excluded.updated_at;

-- name: GetKeyPoints :one
SELECT points FROM task_key_points WHERE task_id = sqlc.arg(task_id);

-- name: DeleteKeyPoints :exec
DELETE FROM task_key_points WHERE task_id = sqlc.arg(task_id);
