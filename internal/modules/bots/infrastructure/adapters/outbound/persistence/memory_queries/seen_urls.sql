-- name: RecordSeenURL :exec
INSERT INTO seen_urls (session_id, url) VALUES (?, ?) ON CONFLICT(session_id, url) DO NOTHING;

-- name: CountSeenURL :one
SELECT COUNT(*) FROM seen_urls WHERE session_id = ? AND url = ?;
