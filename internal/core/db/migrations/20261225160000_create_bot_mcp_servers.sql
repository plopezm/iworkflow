-- +goose Up
-- The MCP servers of each bot, one row per server. A remote server has a URL and may have an auth header and a token; a local one
-- has a command, its arguments and its environment (a JSON object of name to value). The token and the environment values are
-- kept as the other credentials are. read_tools is a JSON list of the tool names the user marked as read: every other tool of the
-- server is a write. The rows go with their bot.
CREATE TABLE bot_mcp_servers (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id <> ''),
    name TEXT NOT NULL CHECK (name <> ''),
    kind TEXT NOT NULL CHECK (kind IN ('remote', 'local')),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    url TEXT NOT NULL DEFAULT '',
    auth_header TEXT NOT NULL DEFAULT '',
    token TEXT NOT NULL DEFAULT '',
    command TEXT NOT NULL DEFAULT '',
    args TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(args)),
    env TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(env)),
    read_tools TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(read_tools)),
    PRIMARY KEY (bot_id, id),
    CHECK ((kind = 'remote' AND url <> '') OR (kind = 'local' AND command <> ''))
);

-- +goose Down
-- The table goes; the bots, their memory and the other tables stay as they were.
DROP TABLE bot_mcp_servers;
