-- name: InsertSession :exec
INSERT INTO sessions (id, kind, created_at) VALUES (?, ?, ?);

-- name: GetSession :one
SELECT id, kind, created_at FROM sessions WHERE id = ?;

-- name: InsertMessage :exec
INSERT INTO messages (session_id, kind, role, content, created_at) VALUES (?, ?, ?, ?, ?);
