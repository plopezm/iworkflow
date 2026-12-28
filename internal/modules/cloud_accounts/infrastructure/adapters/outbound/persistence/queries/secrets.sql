-- name: UpsertSecret :exec
INSERT INTO cloud_account_secrets (account_id, kind, value) VALUES (sqlc.arg(account_id), sqlc.arg(kind), sqlc.arg(value))
ON CONFLICT (account_id, kind) DO UPDATE SET value = excluded.value;

-- name: GetSecret :one
SELECT value FROM cloud_account_secrets WHERE account_id = sqlc.arg(account_id) AND kind = sqlc.arg(kind);

-- name: DeleteAccountSecrets :exec
DELETE FROM cloud_account_secrets WHERE account_id = sqlc.arg(account_id);
