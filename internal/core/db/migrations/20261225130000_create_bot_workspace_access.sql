-- +goose Up
-- The workspaces a bot may see, its extra directories. A row names a registered workspace by its id, never by its path: the
-- path is read again on every use, so a moved workspace follows the bot and a deleted one grants nothing. `write` is 1 when the
-- bot may change files in the workspace (write and edit); reading is always allowed, and the default is read-only. The rows go
-- with their bot.
CREATE TABLE bot_workspace_access (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL CHECK (workspace_id <> ''),
    write INTEGER NOT NULL DEFAULT 0 CHECK (write IN (0, 1)),
    PRIMARY KEY (bot_id, workspace_id)
);

-- +goose Down
-- The table goes; the bots, their memory and the other tables stay as they were.
DROP TABLE bot_workspace_access;
