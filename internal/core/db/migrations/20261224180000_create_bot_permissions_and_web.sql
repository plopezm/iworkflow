-- +goose Up
-- Persistent guardrail state of the bots, so that a permission the user grants survives a restart and a pending request
-- stays visible in the app until the user decides it. The bots never write these tables directly: only the guard, through
-- the store of the bots module, and the screens of the user do.
--
-- bot_permission_requests: one row per request. decision is '' while the request awaits the user.
-- bot_permission_grants: one row per allowance. once = 1 is removed on its first use.
CREATE TABLE bot_permission_requests (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net')),
    target TEXT NOT NULL,
    decision TEXT NOT NULL DEFAULT '' CHECK (decision IN ('', 'allow_once', 'allow_always', 'deny')),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    decided_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_bot_permission_requests_key ON bot_permission_requests(actor, action, target, created_at);
CREATE INDEX idx_bot_permission_requests_open ON bot_permission_requests(decision, created_at);

CREATE TABLE bot_permission_grants (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('read', 'write', 'edit', 'exec', 'net')),
    target TEXT NOT NULL,
    once INTEGER NOT NULL CHECK (once IN (0, 1)),
    decided_by TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_bot_permission_grants_actor ON bot_permission_grants(actor, action);

-- Per-bot exceptions of web_fetch and http_request: a host (exact name or IP literal) and a port, 0 for any port.
CREATE TABLE bot_fetch_exceptions (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    host TEXT NOT NULL,
    port INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    PRIMARY KEY (bot_id, host, port)
);

-- The web search configuration of the app: one row at most. The API key is stored as the provider secrets are, and the
-- screens show only whether one is set.
CREATE TABLE bot_web_search (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    provider TEXT NOT NULL CHECK (provider IN ('searxng', 'brave', 'tavily', 'exa')),
    base_url TEXT NOT NULL DEFAULT '',
    api_key TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE bot_web_search;
DROP TABLE bot_fetch_exceptions;
DROP TABLE bot_permission_grants;
DROP TABLE bot_permission_requests;
