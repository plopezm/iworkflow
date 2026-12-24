-- name: ListNodes :many
SELECT id, name, address, fingerprint, enabled, created_at FROM relay_nodes ORDER BY created_at, id;

-- name: GetNode :one
SELECT id, name, address, fingerprint, enabled, created_at FROM relay_nodes WHERE id = sqlc.arg(id);

-- name: InsertNode :exec
INSERT INTO relay_nodes (id, name, address, fingerprint, enabled, created_at)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(address), sqlc.arg(fingerprint), sqlc.arg(enabled), sqlc.arg(created_at));

-- name: DeleteNode :execrows
DELETE FROM relay_nodes WHERE id = sqlc.arg(id);

-- name: SetNodeEnabled :execrows
UPDATE relay_nodes SET enabled = sqlc.arg(enabled) WHERE id = sqlc.arg(id);
