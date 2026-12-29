-- +goose Up
-- Adds the codex provider kind (the Codex CLI with the user's own login: no secret, no base URL). SQLite cannot change a
-- CHECK constraint in place, so bot_providers is rebuilt. Only the providers are rebuilt: the bots and their rows keep their
-- table. db.Migrate runs the migrations with foreign keys off, so the drop of the old table deletes nothing (with the keys on,
-- a drop would cascade into the bots and their children, or be refused).
-- The broken references before the rebuild. The rebuild may add some, if the copy loses a referenced provider: the guard below
-- then fails the migration, which rolls back, stays pending, and fails again on every start. References that were broken before
-- are not its doing.
CREATE TEMP TABLE codex_fk_before AS SELECT COUNT(*) AS n FROM pragma_foreign_key_check WHERE parent = 'bot_providers';
CREATE TABLE bot_providers_next (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('openai', 'anthropic', 'claude-code', 'codex')),
    base_url TEXT NOT NULL,
    credential_kind TEXT NOT NULL DEFAULT 'api_key' CHECK (credential_kind IN ('api_key', 'token', 'none')),
    secret TEXT NOT NULL DEFAULT ''
);
INSERT INTO bot_providers_next (id, name, kind, base_url, credential_kind, secret)
    SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers;
DROP TABLE bot_providers;
ALTER TABLE bot_providers_next RENAME TO bot_providers;
CREATE TEMP TABLE codex_fk_guard (added INTEGER NOT NULL CHECK (added <= 0));
INSERT INTO codex_fk_guard (added) SELECT (SELECT COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'bot_providers') - n FROM codex_fk_before;
DROP TABLE codex_fk_guard;
DROP TABLE codex_fk_before;

-- +goose Down
-- Reverts bot_providers to the schema of 20261224160000, the last migration that rebuilt it: the migrations between them (MCP
-- servers, MCP revision, search consent, cloud accounts, cloud account secrets) do not touch bot_providers. It refuses (and rolls back) while a codex provider is stored: its kind
-- breaks the older constraint, and removing the row would silently remove the bots that use it.
CREATE TEMP TABLE codex_fk_before AS SELECT COUNT(*) AS n FROM pragma_foreign_key_check WHERE parent = 'bot_providers';
CREATE TABLE bot_providers_prev (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('openai', 'anthropic', 'claude-code')),
    base_url TEXT NOT NULL,
    credential_kind TEXT NOT NULL DEFAULT 'api_key' CHECK (credential_kind IN ('api_key', 'token', 'none')),
    secret TEXT NOT NULL DEFAULT ''
);
INSERT INTO bot_providers_prev (id, name, kind, base_url, credential_kind, secret)
    SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers;
DROP TABLE bot_providers;
ALTER TABLE bot_providers_prev RENAME TO bot_providers;
CREATE TEMP TABLE codex_fk_guard (added INTEGER NOT NULL CHECK (added <= 0));
INSERT INTO codex_fk_guard (added) SELECT (SELECT COUNT(*) FROM pragma_foreign_key_check WHERE parent = 'bot_providers') - n FROM codex_fk_before;
DROP TABLE codex_fk_guard;
DROP TABLE codex_fk_before;
