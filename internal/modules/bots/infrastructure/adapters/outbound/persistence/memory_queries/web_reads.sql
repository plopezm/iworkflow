-- name: MarkWebRead :exec
INSERT INTO web_reads (session_id) VALUES (?) ON CONFLICT(session_id) DO NOTHING;

-- name: CountWebReads :one
SELECT COUNT(*) FROM web_reads WHERE session_id = ?;
