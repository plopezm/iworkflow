-- name: InsertSession :exec
INSERT INTO sessions (id, kind, created_at) VALUES (?, ?, ?);

-- name: GetSession :one
SELECT id, kind, created_at FROM sessions WHERE id = ?;

-- name: InsertMessage :exec
INSERT INTO messages (session_id, kind, role, content, created_at) VALUES (?, ?, ?, ?, ?);

-- name: ListMessagesOfSession :many
SELECT id, session_id, kind, role, content, created_at FROM messages WHERE session_id = sqlc.arg(session_id) ORDER BY id DESC LIMIT sqlc.arg(max_rows);

-- name: ListSessionsOfKind :many
SELECT s.id, s.kind, s.created_at,
  CAST(COALESCE((SELECT m.content FROM messages m WHERE m.session_id = s.id AND m.role = 'user' ORDER BY m.id LIMIT 1), '') AS TEXT) AS first_user,
  CAST(COALESCE((SELECT MAX(m.id) FROM messages m WHERE m.session_id = s.id), 0) AS INTEGER) AS last_message
FROM sessions s
WHERE s.kind = sqlc.arg(kind)
ORDER BY last_message DESC, s.created_at DESC, s.id DESC
LIMIT sqlc.arg(max_rows);
