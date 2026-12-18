-- +goose Up
-- Last good model list of each agent runtime, kept so the UI never waits for the agent CLI. A background probe is
-- the only writer: a failed refresh keeps the list and records the error. `bin` is the executable that produced the list.
CREATE TABLE agent_model_catalog (
    runtime TEXT PRIMARY KEY,
    bin TEXT NOT NULL DEFAULT '',
    models TEXT NOT NULL DEFAULT '[]',
    fetched_at TEXT,
    last_error TEXT NOT NULL DEFAULT '',
    last_error_at TEXT
);

-- +goose Down
DROP TABLE agent_model_catalog;
