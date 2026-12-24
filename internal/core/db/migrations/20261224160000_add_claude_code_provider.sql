-- +goose Up
-- Adds the claude-code provider kind (the Claude Code CLI with the user's own login: no secret, no base URL) and the
-- credential kind 'none' that it stores. SQLite cannot change a CHECK constraint in place, so both tables are rebuilt.
-- The bots are staged in a temporary table first: a parent table cannot be dropped while a child row references it
-- (ON DELETE RESTRICT), and the children are dropped before the parent for that reason.
CREATE TABLE bot_providers_next (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('openai', 'anthropic', 'claude-code')),
    base_url TEXT NOT NULL,
    credential_kind TEXT NOT NULL DEFAULT 'api_key' CHECK (credential_kind IN ('api_key', 'token', 'none')),
    secret TEXT NOT NULL DEFAULT ''
);
INSERT INTO bot_providers_next (id, name, kind, base_url, credential_kind, secret)
    SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers;
CREATE TEMP TABLE bots_staged AS
    SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
    FROM bots;
DROP TABLE bots;
DROP TABLE bot_providers;
ALTER TABLE bot_providers_next RENAME TO bot_providers;
CREATE TABLE bots (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    system_prompt TEXT NOT NULL DEFAULT '',
    chat_provider_id TEXT NOT NULL REFERENCES bot_providers(id) ON DELETE RESTRICT,
    chat_model TEXT NOT NULL,
    effort TEXT NOT NULL DEFAULT '' CHECK (effort IN ('', 'low', 'medium', 'high')),
    embedding_provider_id TEXT REFERENCES bot_providers(id) ON DELETE RESTRICT,
    embedding_model TEXT NOT NULL DEFAULT '',
    workdir TEXT NOT NULL,
    toolsets TEXT NOT NULL DEFAULT '[]',
    paused INTEGER NOT NULL DEFAULT 0
);
INSERT INTO bots (id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused)
    SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
    FROM bots_staged;
DROP TABLE bots_staged;
CREATE INDEX idx_bots_chat_provider ON bots(chat_provider_id);
CREATE INDEX idx_bots_embedding_provider ON bots(embedding_provider_id);

-- +goose Down
-- Reverts the rebuild. It refuses (and rolls back) while a claude-code provider or a 'none' credential is stored: those
-- rows break the older constraints, and removing them would silently remove the bots that use them.
CREATE TABLE bot_providers_prev (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('openai', 'anthropic')),
    base_url TEXT NOT NULL,
    credential_kind TEXT NOT NULL DEFAULT 'api_key' CHECK (credential_kind IN ('api_key', 'token')),
    secret TEXT NOT NULL DEFAULT ''
);
INSERT INTO bot_providers_prev (id, name, kind, base_url, credential_kind, secret)
    SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers;
CREATE TEMP TABLE bots_staged AS
    SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
    FROM bots;
DROP TABLE bots;
DROP TABLE bot_providers;
ALTER TABLE bot_providers_prev RENAME TO bot_providers;
CREATE TABLE bots (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    system_prompt TEXT NOT NULL DEFAULT '',
    chat_provider_id TEXT NOT NULL REFERENCES bot_providers(id) ON DELETE RESTRICT,
    chat_model TEXT NOT NULL,
    effort TEXT NOT NULL DEFAULT '' CHECK (effort IN ('', 'low', 'medium', 'high')),
    embedding_provider_id TEXT REFERENCES bot_providers(id) ON DELETE RESTRICT,
    embedding_model TEXT NOT NULL DEFAULT '',
    workdir TEXT NOT NULL,
    toolsets TEXT NOT NULL DEFAULT '[]',
    paused INTEGER NOT NULL DEFAULT 0
);
INSERT INTO bots (id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused)
    SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
    FROM bots_staged;
DROP TABLE bots_staged;
CREATE INDEX idx_bots_chat_provider ON bots(chat_provider_id);
CREATE INDEX idx_bots_embedding_provider ON bots(embedding_provider_id);
