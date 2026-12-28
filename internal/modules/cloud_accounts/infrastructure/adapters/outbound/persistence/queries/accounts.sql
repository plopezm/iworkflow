-- name: ListAccounts :many
SELECT id, alias, kind, auth, client_id, tenant, authority_url, resource_uri, redirect_port, ews_url, user_name,
       connected, last_error
FROM cloud_accounts
ORDER BY alias ASC;

-- name: GetAccount :one
SELECT id, alias, kind, auth, client_id, tenant, authority_url, resource_uri, redirect_port, ews_url, user_name,
       connected, last_error
FROM cloud_accounts
WHERE id = sqlc.arg(id);

-- name: InsertAccount :exec
INSERT INTO cloud_accounts (
    id, alias, kind, auth, client_id, tenant, authority_url, resource_uri, redirect_port, ews_url, user_name,
    connected, last_error
) VALUES (
    sqlc.arg(id), sqlc.arg(alias), sqlc.arg(kind), sqlc.arg(auth), sqlc.arg(client_id), sqlc.arg(tenant),
    sqlc.arg(authority_url), sqlc.arg(resource_uri), sqlc.arg(redirect_port), sqlc.arg(ews_url), sqlc.arg(user_name),
    sqlc.arg(connected), sqlc.arg(last_error)
);

-- name: DeleteAccount :execrows
DELETE FROM cloud_accounts WHERE id = sqlc.arg(id);

-- name: SetAccountConnection :execrows
UPDATE cloud_accounts
SET connected = sqlc.arg(connected), last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id);

-- name: SetAccountLastError :execrows
UPDATE cloud_accounts SET last_error = sqlc.arg(last_error) WHERE id = sqlc.arg(id);

-- name: ListAssignments :many
SELECT account_id, bot_id FROM cloud_account_bots ORDER BY bot_id ASC;

-- name: ListAssignmentsForAccount :many
SELECT bot_id FROM cloud_account_bots WHERE account_id = sqlc.arg(account_id) ORDER BY bot_id ASC;

-- name: DeleteAssignmentsForAccount :exec
DELETE FROM cloud_account_bots WHERE account_id = sqlc.arg(account_id);

-- name: InsertAssignment :exec
INSERT INTO cloud_account_bots (account_id, bot_id) VALUES (sqlc.arg(account_id), sqlc.arg(bot_id));

-- name: ListAccountsForBot :many
SELECT a.id, a.alias, a.kind, a.auth, a.client_id, a.tenant, a.authority_url, a.resource_uri, a.redirect_port,
       a.ews_url, a.user_name, a.connected, a.last_error
FROM cloud_accounts a
JOIN cloud_account_bots b ON b.account_id = a.id
WHERE b.bot_id = sqlc.arg(bot_id)
ORDER BY a.alias ASC;
