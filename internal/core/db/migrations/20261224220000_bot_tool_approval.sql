-- +goose Up
-- The guard stores one more action: tool, a call of a bot tool that writes outside the bot's profile. Its target is the scope
-- and the digest of the arguments. A request keeps the summary the user reads before deciding it, and notified_at marks that
-- the user was told about it (0 when not): an open request is announced once. SQLite cannot alter a CHECK constraint, so both
-- permission tables are rebuilt with the same rows and indexes; only the list of actions and the request columns change.
CREATE TABLE bot_permission_requests_new (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net', 'http_request', 'tool')),
    target TEXT NOT NULL,
    decision TEXT NOT NULL DEFAULT '' CHECK (decision IN ('', 'allow_once', 'allow_always', 'deny')),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    decided_at INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    notified_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO bot_permission_requests_new (id, actor, action, target, decision, decided_by, created_at, decided_at)
    SELECT id, actor, action, target, decision, decided_by, created_at, decided_at FROM bot_permission_requests;
DROP TABLE bot_permission_requests;
ALTER TABLE bot_permission_requests_new RENAME TO bot_permission_requests;
CREATE INDEX idx_bot_permission_requests_key ON bot_permission_requests(actor, action, target, created_at);
CREATE INDEX idx_bot_permission_requests_open ON bot_permission_requests(decision, created_at);

CREATE TABLE bot_permission_grants_new (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net', 'http_request', 'tool')),
    target TEXT NOT NULL,
    once INTEGER NOT NULL CHECK (once IN (0, 1)),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
INSERT INTO bot_permission_grants_new (id, actor, action, target, once, decided_by, created_at)
    SELECT id, actor, action, target, once, decided_by, created_at FROM bot_permission_grants;
DROP TABLE bot_permission_grants;
ALTER TABLE bot_permission_grants_new RENAME TO bot_permission_grants;
CREATE INDEX idx_bot_permission_grants_actor ON bot_permission_grants(actor, action);

-- +goose Down
-- The tool rows cannot exist under the old list of actions, so they are removed first (the requests and grants they stood for
-- are dropped with them). The summary and the notice mark go with their table. Every other row, and every index, is kept.
DELETE FROM bot_permission_requests WHERE action = 'tool';
DELETE FROM bot_permission_grants WHERE action = 'tool';

CREATE TABLE bot_permission_requests_old (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net', 'http_request')),
    target TEXT NOT NULL,
    decision TEXT NOT NULL DEFAULT '' CHECK (decision IN ('', 'allow_once', 'allow_always', 'deny')),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    decided_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO bot_permission_requests_old (id, actor, action, target, decision, decided_by, created_at, decided_at)
    SELECT id, actor, action, target, decision, decided_by, created_at, decided_at FROM bot_permission_requests;
DROP TABLE bot_permission_requests;
ALTER TABLE bot_permission_requests_old RENAME TO bot_permission_requests;
CREATE INDEX idx_bot_permission_requests_key ON bot_permission_requests(actor, action, target, created_at);
CREATE INDEX idx_bot_permission_requests_open ON bot_permission_requests(decision, created_at);

CREATE TABLE bot_permission_grants_old (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net', 'http_request')),
    target TEXT NOT NULL,
    once INTEGER NOT NULL CHECK (once IN (0, 1)),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
INSERT INTO bot_permission_grants_old (id, actor, action, target, once, decided_by, created_at)
    SELECT id, actor, action, target, once, decided_by, created_at FROM bot_permission_grants;
DROP TABLE bot_permission_grants;
ALTER TABLE bot_permission_grants_old RENAME TO bot_permission_grants;
CREATE INDEX idx_bot_permission_grants_actor ON bot_permission_grants(actor, action);
