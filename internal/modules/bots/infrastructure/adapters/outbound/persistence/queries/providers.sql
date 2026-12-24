-- name: ListProviders :many
SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers ORDER BY name COLLATE NOCASE, id;

-- name: GetProvider :one
SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers WHERE id = ?;

-- name: InsertProvider :exec
INSERT INTO bot_providers (id, name, kind, credential_kind, base_url, secret) VALUES (?, ?, ?, ?, ?, ?);

-- name: UpdateProvider :execrows
UPDATE bot_providers SET name = ?, kind = ?, credential_kind = ?, base_url = ?, secret = ? WHERE id = ?;

-- name: DeleteProvider :execrows
DELETE FROM bot_providers WHERE id = ?;
