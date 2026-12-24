-- +goose Up
-- Model providers a bot can talk to. `kind` is the wire protocol (openai-compatible or anthropic); `credential_kind`
-- says whether `secret` is an API key or a subscription token. The secret is stored as is (it lives next to the
-- data it would protect) and is never shown or logged.
CREATE TABLE bot_providers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('openai', 'anthropic')),
    base_url TEXT NOT NULL,
    credential_kind TEXT NOT NULL DEFAULT 'api_key' CHECK (credential_kind IN ('api_key', 'token')),
    secret TEXT NOT NULL DEFAULT ''
);

-- A bot's configuration. Its memory lives in its own SQLite file (<data home>/bots/<id>.db), not here. `workdir` is
-- the absolute directory the bot is confined to (the guard enforces it); `effort` is the reasoning effort or ''.
-- Providers are RESTRICTed: one in use by a bot cannot be deleted. `toolsets` is a JSON array of names.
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
CREATE INDEX idx_bots_chat_provider ON bots(chat_provider_id);
CREATE INDEX idx_bots_embedding_provider ON bots(embedding_provider_id);

-- +goose Down
DROP TABLE bots;
DROP TABLE bot_providers;
