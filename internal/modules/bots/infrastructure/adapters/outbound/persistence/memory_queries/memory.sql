-- name: InsertMemory :exec
INSERT INTO memories (id, content, created_at, updated_at) VALUES (?, ?, ?, ?);

-- name: UpdateMemory :execrows
UPDATE memories SET content = ?, updated_at = ? WHERE id = ?;

-- name: GetMemory :one
SELECT id, content, created_at, updated_at FROM memories WHERE id = ?;

-- name: ListMemories :many
SELECT id, content, created_at, updated_at FROM memories ORDER BY updated_at DESC, id;

-- name: DeleteMemory :execrows
DELETE FROM memories WHERE id = ?;

-- name: DeleteChunksOfMemory :exec
DELETE FROM chunks WHERE memory_id = ?;

-- name: InsertChunk :exec
INSERT INTO chunks (memory_id, idx, text, embedding, model, dim) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListChunkVectorsOfModel :many
SELECT memory_id, idx, text, model, embedding FROM chunks WHERE embedding IS NOT NULL AND model = sqlc.arg(model);

-- name: CountChunksWithoutVectorOfModel :one
SELECT COUNT(*) FROM chunks WHERE embedding IS NULL OR model <> sqlc.arg(model);
