-- name: InsertChange :exec
INSERT INTO changes (id, entity, entity_key, action, actor, before_state, after_state, reverts, reverted_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetChange :one
SELECT id, entity, entity_key, action, actor, before_state, after_state, reverts, reverted_by, created_at
FROM changes WHERE id = ?;

-- name: ListChanges :many
SELECT id, entity, entity_key, action, actor, before_state, after_state, reverts, reverted_by, created_at
FROM changes ORDER BY seq DESC LIMIT sqlc.arg(max_rows);

-- name: LatestChangeOfEntity :one
SELECT id, entity, entity_key, action, actor, before_state, after_state, reverts, reverted_by, created_at
FROM changes WHERE entity = sqlc.arg(entity) AND entity_key = sqlc.arg(entity_key) ORDER BY seq DESC LIMIT 1;

-- name: MarkChangeReverted :execrows
UPDATE changes SET reverted_by = sqlc.arg(reverted_by) WHERE id = sqlc.arg(id) AND reverted_by = '';

-- name: GetTurnsSinceChange :one
SELECT turns_since_change FROM learning_state WHERE id = 1;

-- name: SetTurnsSinceChange :exec
INSERT INTO learning_state (id, turns_since_change) VALUES (1, ?)
ON CONFLICT (id) DO UPDATE SET turns_since_change = excluded.turns_since_change;
