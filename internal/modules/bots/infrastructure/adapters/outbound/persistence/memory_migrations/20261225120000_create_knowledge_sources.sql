-- +goose Up
-- The knowledge sources a bot ingested: a text it was given, or a web page it read. A source is stored as a memory, whose
-- id it keeps, with its chunks; removing the memory removes the source. Two sources of one kind never share a locator: the
-- name of a text, or the canonical address of a page. Ingesting the same source again replaces its memory.
CREATE TABLE knowledge_sources (
    memory_id TEXT PRIMARY KEY REFERENCES memories(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('text', 'url')),
    locator TEXT NOT NULL,
    UNIQUE (kind, locator)
);

-- +goose Down
DROP TABLE knowledge_sources;
