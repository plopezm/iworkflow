-- +goose Up
-- The answer to the first-run question about the managed SearXNG: one row at most. No row means nobody has answered yet; a
-- row keeps the answer, yes (1) or no (0). Nothing is downloaded or started without a yes.
CREATE TABLE bot_search_consent (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

-- +goose Down
DROP TABLE bot_search_consent;
