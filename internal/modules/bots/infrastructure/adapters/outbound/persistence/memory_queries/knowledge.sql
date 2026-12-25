-- name: InsertKnowledgeSource :exec
INSERT INTO knowledge_sources (memory_id, kind, locator) VALUES (?, ?, ?);

-- name: FindKnowledgeSource :one
SELECT memory_id, kind, locator FROM knowledge_sources WHERE kind = ? AND locator = ?;

-- name: GetKnowledgeSource :one
SELECT memory_id, kind, locator FROM knowledge_sources WHERE memory_id = ?;

-- name: ListKnowledgeSources :many
SELECT memory_id, kind, locator FROM knowledge_sources ORDER BY locator, memory_id;

-- name: CountKnowledgeSources :one
SELECT COUNT(*) FROM knowledge_sources;
