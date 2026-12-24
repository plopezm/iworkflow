-- +goose Up
-- The history of the bot's own changes to its memories and skills. Each row keeps the snapshot of the entity before and
-- after the change (JSON; empty when the state does not exist) and who made it. reverted_by names the change that
-- reverted this one; it is set at most once. seq orders the history; id is the public identifier.
CREATE TABLE changes (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    entity TEXT NOT NULL CHECK (entity IN ('memory', 'skill')),
    entity_key TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('create', 'update', 'delete')),
    actor TEXT NOT NULL CHECK (actor IN ('bot', 'user')),
    before_state TEXT NOT NULL DEFAULT '',
    after_state TEXT NOT NULL DEFAULT '',
    reverts TEXT NOT NULL DEFAULT '',
    reverted_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_changes_entity ON changes(entity, entity_key, seq);

-- The turns since the bot last changed its memory or skills, behind the reminders to persist what it learned. One row.
CREATE TABLE learning_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    turns_since_change INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE learning_state;
DROP TABLE changes;
