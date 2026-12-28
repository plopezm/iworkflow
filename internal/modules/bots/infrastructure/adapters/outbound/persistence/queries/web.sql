-- name: ListFetchExceptions :many
SELECT host, port FROM bot_fetch_exceptions WHERE bot_id = ? ORDER BY host, port;

-- name: InsertFetchException :exec
-- ON CONFLICT rather than OR IGNORE: OR IGNORE would also drop a row that breaks the port CHECK without any error.
INSERT INTO bot_fetch_exceptions (bot_id, host, port) VALUES (?, ?, ?)
ON CONFLICT (bot_id, host, port) DO NOTHING;

-- name: DeleteFetchException :execrows
DELETE FROM bot_fetch_exceptions WHERE bot_id = ? AND host = ? AND port = ?;

-- name: GetWebSearch :one
SELECT provider, base_url, api_key FROM bot_web_search WHERE id = 1;

-- name: UpsertWebSearch :exec
INSERT INTO bot_web_search (id, provider, base_url, api_key) VALUES (1, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET provider = excluded.provider, base_url = excluded.base_url, api_key = excluded.api_key;

-- name: DeleteWebSearch :execrows
DELETE FROM bot_web_search WHERE id = 1;

-- name: GetSearchConsent :one
SELECT enabled FROM bot_search_consent WHERE id = 1;

-- name: UpsertSearchConsent :exec
INSERT INTO bot_search_consent (id, enabled) VALUES (1, ?)
ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled;

-- name: InsertSearchConsent :execrows
-- Stores the answer only when none is stored: the first-run dialog must not overwrite a choice made meanwhile.
INSERT INTO bot_search_consent (id, enabled) VALUES (1, ?)
ON CONFLICT(id) DO NOTHING;
