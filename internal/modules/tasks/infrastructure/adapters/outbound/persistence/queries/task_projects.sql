-- name: InsertTaskProject :exec
INSERT INTO task_projects (task_id, workspace_id, position, base_branch)
VALUES (sqlc.arg(task_id), sqlc.arg(workspace_id), sqlc.arg(position), sqlc.arg(base_branch));

-- name: ListTaskProjects :many
SELECT workspace_id, base_branch
FROM task_projects
WHERE task_id = sqlc.arg(task_id)
ORDER BY position ASC;

-- name: DeleteTaskProjects :exec
DELETE FROM task_projects WHERE task_id = sqlc.arg(task_id);
