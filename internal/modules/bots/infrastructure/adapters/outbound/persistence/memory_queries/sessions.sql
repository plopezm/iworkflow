-- name: InsertSession :exec
INSERT INTO sessions (id, kind, created_at) VALUES (?, ?, ?);

-- name: GetSession :one
SELECT id, kind, created_at FROM sessions WHERE id = ?;

-- name: InsertMessage :exec
INSERT INTO messages (session_id, kind, role, content, created_at) VALUES (?, ?, ?, ?, ?);

-- name: ListMessagesOfSession :many
SELECT id, session_id, kind, role, content, created_at FROM messages WHERE session_id = sqlc.arg(session_id) ORDER BY id DESC LIMIT sqlc.arg(max_rows);
