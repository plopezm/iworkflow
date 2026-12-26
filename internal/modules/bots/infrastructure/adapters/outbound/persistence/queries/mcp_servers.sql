-- name: ListBotMCPServers :many
SELECT id, name, kind, enabled, url, auth_header, token, command, args, env, read_tools, revision FROM bot_mcp_servers WHERE bot_id = ? ORDER BY name, id;

-- name: GetBotMCPServer :one
SELECT id, name, kind, enabled, url, auth_header, token, command, args, env, read_tools, revision FROM bot_mcp_servers WHERE bot_id = ? AND id = ?;

-- name: InsertBotMCPServer :exec
INSERT INTO bot_mcp_servers (bot_id, id, name, kind, enabled, url, auth_header, token, command, args, env, read_tools, revision) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateBotMCPServer :execrows
UPDATE bot_mcp_servers SET name = ?, kind = ?, enabled = ?, url = ?, auth_header = ?, token = ?, command = ?, args = ?, env = ?, read_tools = ?, revision = ? WHERE bot_id = ? AND id = ?;

-- name: DeleteBotMCPServer :execrows
DELETE FROM bot_mcp_servers WHERE bot_id = ? AND id = ?;
