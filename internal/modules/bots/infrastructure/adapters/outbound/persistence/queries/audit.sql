-- name: InsertGuardAudit :exec
INSERT INTO bot_guard_audit (
    occurred_at, actor, action, target, outcome, decision, decided_by, pending_id, error, run_id, sandboxed, exit_code,
    duration_nanos, timed_out
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListGuardAudit :many
SELECT occurred_at, actor, action, target, outcome, decision, decided_by, pending_id, error, run_id, sandboxed, exit_code,
    duration_nanos, timed_out
FROM bot_guard_audit
WHERE id IN (SELECT id FROM bot_guard_audit ORDER BY id DESC LIMIT ?)
ORDER BY id;
