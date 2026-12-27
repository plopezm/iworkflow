-- +goose Up
-- The secrets of the cloud accounts (client secret, token set, password) live in SQLite as plain text, like the other
-- integration tokens of the app. One row per account and kind; deleting the account deletes its secrets.
CREATE TABLE cloud_account_secrets (
    account_id TEXT NOT NULL REFERENCES cloud_accounts(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('client_secret', 'token', 'password')),
    value TEXT NOT NULL CHECK (value <> ''),
    PRIMARY KEY (account_id, kind)
);

-- Accounts connected before this table existed have no stored secret.
-- They are marked disconnected, so the Settings section shows them as needing a new sign-in.
UPDATE cloud_accounts SET connected = 0 WHERE connected = 1;

-- +goose Down
DROP TABLE cloud_account_secrets;
