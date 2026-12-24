-- sqlc view only, used by the memory_fts_queries block. sqlc's SQLite parser does not understand FTS5 virtual tables, so
-- the joined tables are declared here with the columns the full-text queries read. Not migrated nor embedded: the real
-- definitions are the goose migrations in memory_migrations.
CREATE TABLE chunks (
    id INTEGER PRIMARY KEY,
    memory_id TEXT NOT NULL,
    idx INTEGER NOT NULL,
    text TEXT NOT NULL
);
CREATE TABLE chunks_fts (text TEXT);
CREATE TABLE messages (
    id INTEGER PRIMARY KEY,
    session_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE TABLE messages_fts (content TEXT);
