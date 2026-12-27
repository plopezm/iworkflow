-- +goose Up
-- Adds the codex provider kind (the Codex CLI with the user's own login: no secret, no base URL). SQLite cannot change a
-- CHECK constraint in place, so bot_providers is rebuilt. Only the providers are rebuilt: the bots and their rows keep their
-- table. db.Migrate runs the migrations with foreign keys off, so the drop of the old table deletes nothing (with the keys on,
-- a drop would cascade into the bots and their children, or be refused).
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

-- +goose Down
-- Reverts to the schema of 20261224160000. It refuses (and rolls back) while a codex provider is stored: its kind breaks the
-- older constraint, and removing the row would silently remove the bots that use it.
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
