-- +goose Up
-- The audit trail of the bots' guardrail, kept in the main database. One row per event the guard records: each
-- authorization, each decision the user makes, and each command the executor starts or ends. Rows are never pruned: the
-- permission requests are pruned, the trail is not, so a decision keeps who made it and when.
-- action and outcome are not checked: a record of a refused request must be storable as it is.
CREATE TABLE bot_guard_audit (
    id INTEGER PRIMARY KEY,
    occurred_at INTEGER NOT NULL,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    outcome TEXT NOT NULL,
    decision TEXT NOT NULL DEFAULT '',
    decided_by TEXT NOT NULL DEFAULT '',
    pending_id TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    sandboxed INTEGER NOT NULL DEFAULT 0 CHECK (sandboxed IN (0, 1)),
    exit_code INTEGER NOT NULL DEFAULT 0,
    duration_nanos INTEGER NOT NULL DEFAULT 0,
    timed_out INTEGER NOT NULL DEFAULT 0 CHECK (timed_out IN (0, 1))
);

-- +goose Down
DROP TABLE bot_guard_audit;
