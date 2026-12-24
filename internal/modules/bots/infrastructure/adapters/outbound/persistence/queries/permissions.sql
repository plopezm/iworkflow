-- name: ListGrantsOfActorAction :many
SELECT id, actor, action, target, once, decided_by, created_at FROM bot_permission_grants WHERE actor = ? AND action = ? ORDER BY created_at, id;

-- name: InsertGrant :exec
INSERT INTO bot_permission_grants (id, actor, action, target, once, decided_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DeleteOnceGrant :execrows
DELETE FROM bot_permission_grants WHERE id = ? AND once = 1;

-- name: LatestRequestForKey :one
SELECT id, actor, action, target, decision, decided_by, created_at, decided_at, summary, notified_at, detail FROM bot_permission_requests WHERE actor = ? AND action = ? AND target = ? ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: OpenRequestForKey :one
SELECT id, actor, action, target, decision, decided_by, created_at, decided_at, summary, notified_at, detail FROM bot_permission_requests WHERE actor = ? AND action = ? AND target = ? AND decision = '' ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: InsertRequest :exec
INSERT INTO bot_permission_requests (id, actor, action, target, decision, decided_by, created_at, decided_at, summary, detail) VALUES (?, ?, ?, ?, '', '', ?, 0, ?, ?);

-- name: PruneDecidedRequestsForKey :exec
DELETE FROM bot_permission_requests WHERE actor = ? AND action = ? AND target = ? AND decision <> '';

-- name: PruneDecidedRequestsOverCap :exec
DELETE FROM bot_permission_requests WHERE decision <> '' AND id NOT IN (SELECT id FROM bot_permission_requests WHERE decision <> '' ORDER BY decided_at DESC, id DESC LIMIT ?);

-- name: GetRequest :one
SELECT id, actor, action, target, decision, decided_by, created_at, decided_at, summary, notified_at, detail FROM bot_permission_requests WHERE id = ?;

-- name: ResolveRequest :execrows
UPDATE bot_permission_requests SET decision = ?, decided_by = ?, decided_at = ? WHERE id = ? AND decision = '';

-- name: ClaimRequestNotice :execrows
UPDATE bot_permission_requests SET notified_at = ? WHERE id = ? AND decision = '' AND notified_at = 0;

-- name: ReleaseRequestNotice :exec
UPDATE bot_permission_requests SET notified_at = 0 WHERE id = ?;

-- name: ListOpenRequests :many
SELECT id, actor, action, target, decision, decided_by, created_at, decided_at, summary, notified_at, detail FROM bot_permission_requests WHERE decision = '' ORDER BY created_at, id LIMIT ?;

-- name: ListDecidedRequests :many
SELECT id, actor, action, target, decision, decided_by, created_at, decided_at, summary, notified_at, detail FROM bot_permission_requests WHERE decision <> '' ORDER BY decided_at DESC, id DESC LIMIT ?;

-- name: ListGrants :many
SELECT id, actor, action, target, once, decided_by, created_at FROM bot_permission_grants ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: DeleteGrant :execrows
DELETE FROM bot_permission_grants WHERE id = ?;

-- name: GetGrant :one
SELECT id, actor, action, target, once, decided_by, created_at FROM bot_permission_grants WHERE id = ?;
