-- +goose Up
-- A knowledge source can also be a file, a folder of files, an issue or a pull request. SQLite cannot change a CHECK, so the
-- table is rebuilt with its rows: each source keeps its memory and its locator.
CREATE TABLE knowledge_sources_next (
    memory_id TEXT PRIMARY KEY REFERENCES memories(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('text', 'url', 'file', 'folder', 'issue', 'pr')),
    locator TEXT NOT NULL,
    UNIQUE (kind, locator)
);
INSERT INTO knowledge_sources_next (memory_id, kind, locator) SELECT memory_id, kind, locator FROM knowledge_sources;
DROP TABLE knowledge_sources;
ALTER TABLE knowledge_sources_next RENAME TO knowledge_sources;

-- +goose Down
-- Sources of the new kinds are dropped; their memories stay as plain memories.
CREATE TABLE knowledge_sources_previous (
    memory_id TEXT PRIMARY KEY REFERENCES memories(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('text', 'url')),
    locator TEXT NOT NULL,
    UNIQUE (kind, locator)
);
INSERT INTO knowledge_sources_previous (memory_id, kind, locator) SELECT memory_id, kind, locator FROM knowledge_sources WHERE kind IN ('text', 'url');
DROP TABLE knowledge_sources;
ALTER TABLE knowledge_sources_previous RENAME TO knowledge_sources;
