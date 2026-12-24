-- +goose Up
-- The addresses a conversation has seen: those of a web_search result and those a user message names. A web_fetch or
-- http_request to an address the conversation has not seen needs the user's permission once the conversation has read the
-- web. Rows are never removed: no tool and no screen clears them, and they go away only with the bot's file.
CREATE TABLE seen_urls (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    PRIMARY KEY (session_id, url)
);

-- +goose Down
DROP TABLE seen_urls;
