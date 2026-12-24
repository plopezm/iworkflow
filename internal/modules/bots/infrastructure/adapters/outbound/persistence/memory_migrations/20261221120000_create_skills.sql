-- +goose Up
-- Skills of the bot: markdown instructions the model loads on demand, or scripts the bot runs with the model's input.
-- `command` is a JSON array of strings (the argv), `input_schema` the JSON schema of the input, and `timeout_seconds`
-- the run timeout of a script (0 for a markdown skill). The name is unique within the bot's file.
CREATE TABLE skills (
    name TEXT PRIMARY KEY,
    description TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('markdown', 'script')),
    instructions TEXT NOT NULL DEFAULT '',
    command TEXT NOT NULL DEFAULT '[]',
    input_schema TEXT NOT NULL DEFAULT '',
    timeout_seconds INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE skills;
