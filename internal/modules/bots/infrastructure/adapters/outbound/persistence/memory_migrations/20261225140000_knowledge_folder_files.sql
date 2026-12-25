-- +goose Up
-- The files of a folder source. A folder keeps one memory per file: each file is a memory of its own, linked to its folder
-- source, which is the only source the table names. The folder's own memory holds the list of its files. Removing the folder
-- removes its files; a file is never a source of its own.
CREATE TABLE knowledge_folder_files (
    memory_id TEXT PRIMARY KEY REFERENCES memories(id) ON DELETE CASCADE,
    folder_id TEXT NOT NULL REFERENCES knowledge_sources(memory_id) ON DELETE CASCADE,
    file TEXT NOT NULL,
    UNIQUE (folder_id, file)
);

-- +goose Down
DROP TABLE knowledge_folder_files;
