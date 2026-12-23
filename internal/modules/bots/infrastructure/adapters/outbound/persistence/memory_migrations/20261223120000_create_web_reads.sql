-- +goose Up
-- The sessions that read web content: a web_search, web_fetch or http_request call ran in them. A row is written and
-- never removed: no tool and no screen clears it, and it goes away only with the bot's file. Once a session is marked,
-- its later http_request calls with POST, PUT, PATCH or DELETE need the user's permission.
CREATE TABLE web_reads (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE web_reads;
