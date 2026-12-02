-- name: InsertTaskProject :exec
INSERT INTO task_projects (task_id, workspace_id, position, base_branch)
VALUES (sqlc.arg(task_id), sqlc.arg(workspace_id), sqlc.arg(position), sqlc.arg(base_branch));

-- name: ListTaskProjects :many
SELECT workspace_id, base_branch, merged, base_sha, head_sha
FROM task_projects
WHERE task_id = sqlc.arg(task_id)
ORDER BY position ASC;

-- name: MarkTaskProjectMerged :execrows
UPDATE task_projects
SET merged = 1, base_sha = sqlc.narg(base_sha), head_sha = sqlc.narg(head_sha)
WHERE task_id = sqlc.arg(task_id) AND workspace_id = sqlc.arg(workspace_id);

-- name: SetTaskProjectRange :execrows
UPDATE task_projects
SET base_sha = sqlc.arg(base_sha), head_sha = sqlc.arg(head_sha)
WHERE task_id = sqlc.arg(task_id) AND workspace_id = sqlc.arg(workspace_id);

-- name: ClearTaskProjectRange :execrows
UPDATE task_projects
SET base_sha = NULL, head_sha = NULL
WHERE task_id = sqlc.arg(task_id) AND workspace_id = sqlc.arg(workspace_id);

-- name: DeleteTaskProjects :exec
DELETE FROM task_projects WHERE task_id = sqlc.arg(task_id);
