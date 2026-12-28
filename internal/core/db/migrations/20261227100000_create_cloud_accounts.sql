-- +goose Up
-- Accounts a bot can read and write through the cloud facade (Google, Microsoft 365, on-premises Exchange). Only
-- non-secret configuration lives here: client secrets, tokens and passwords live in cloud_account_secrets (next migration), never here.
-- `connected` says whether the vault holds a usable credential; `last_error` is a safe, fixed message (never a token,
-- a code or a provider response body).
CREATE TABLE cloud_accounts (
    id TEXT PRIMARY KEY,
    alias TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('google', 'microsoft', 'exchange')),
    auth TEXT NOT NULL CHECK (auth IN ('oauth', 'adfs', 'password')),
    client_id TEXT NOT NULL DEFAULT '',
    tenant TEXT NOT NULL DEFAULT '',
    authority_url TEXT NOT NULL DEFAULT '',
    resource_uri TEXT NOT NULL DEFAULT '',
    redirect_port INTEGER NOT NULL DEFAULT 0 CHECK (redirect_port BETWEEN 0 AND 65535),
    ews_url TEXT NOT NULL DEFAULT '',
    user_name TEXT NOT NULL DEFAULT '',
    connected INTEGER NOT NULL DEFAULT 0 CHECK (connected IN (0, 1)),
    last_error TEXT NOT NULL DEFAULT '',
    CHECK (
        (kind IN ('google', 'microsoft') AND auth = 'oauth')
        OR (kind = 'exchange' AND auth IN ('adfs', 'password'))
    )
);

-- The bots that may use an account. An account with no rows is visible to no bot.
CREATE TABLE cloud_account_bots (
    account_id TEXT NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    PRIMARY KEY (account_id, bot_id)
);
CREATE INDEX idx_cloud_account_bots_bot ON cloud_account_bots(bot_id);

-- +goose Down
DROP INDEX idx_cloud_account_bots_bot;
DROP TABLE cloud_account_bots;
DROP TABLE cloud_accounts;
