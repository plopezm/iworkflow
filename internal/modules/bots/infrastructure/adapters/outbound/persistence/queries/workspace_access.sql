-- name: ListBotWorkspaceAccess :many
SELECT workspace_id, write, real_path FROM bot_workspace_access WHERE bot_id = ? ORDER BY workspace_id;

-- name: DeleteBotWorkspaceAccess :exec
DELETE FROM bot_workspace_access WHERE bot_id = ?;

-- name: InsertBotWorkspaceAccess :exec
INSERT INTO bot_workspace_access (bot_id, workspace_id, write, real_path) VALUES (?, ?, ?, ?);
