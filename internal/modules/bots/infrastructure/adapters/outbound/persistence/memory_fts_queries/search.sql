-- name: MatchChunks :many
SELECT c.memory_id, c.idx, c.text
FROM chunks_fts
JOIN chunks c ON c.id = chunks_fts.rowid
WHERE chunks_fts.text MATCH sqlc.arg(query)
ORDER BY bm25(chunks_fts)
LIMIT sqlc.arg(max_rows);

-- name: MatchMessages :many
SELECT m.session_id, m.kind, m.role, m.content, m.created_at
FROM messages_fts
JOIN messages m ON m.id = messages_fts.rowid
WHERE messages_fts.content MATCH sqlc.arg(query)
ORDER BY bm25(messages_fts)
LIMIT sqlc.arg(max_rows);
