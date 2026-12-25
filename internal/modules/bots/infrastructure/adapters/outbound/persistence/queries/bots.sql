-- name: ListBots :many
SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused, workdir_real
FROM bots ORDER BY name COLLATE NOCASE, id;

-- name: GetBot :one
SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused, workdir_real
FROM bots WHERE id = ?;

-- name: InsertBot :exec
INSERT INTO bots (id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused, workdir_real)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateBot :execrows
UPDATE bots SET name = ?, system_prompt = ?, chat_provider_id = ?, chat_model = ?, effort = ?, embedding_provider_id = ?,
    embedding_model = ?, workdir = ?, workdir_real = ?, toolsets = ?, paused = ?
WHERE id = ?;

-- name: RecordBotDirectory :execrows
-- Stores the real path of the directory only while the bot still has that directory and no other record.
UPDATE bots SET workdir_real = sqlc.arg(real_path)
WHERE id = sqlc.arg(id) AND workdir = sqlc.arg(workdir) AND (workdir_real = '' OR workdir_real = sqlc.arg(real_path));

-- name: DeleteBot :execrows
DELETE FROM bots WHERE id = ?;
