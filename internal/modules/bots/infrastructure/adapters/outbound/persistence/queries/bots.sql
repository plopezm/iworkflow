-- name: ListBots :many
SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
FROM bots ORDER BY name COLLATE NOCASE, id;

-- name: GetBot :one
SELECT id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused
FROM bots WHERE id = ?;

-- name: InsertBot :exec
INSERT INTO bots (id, name, system_prompt, chat_provider_id, chat_model, effort, embedding_provider_id, embedding_model, workdir, toolsets, paused)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateBot :execrows
UPDATE bots SET name = ?, system_prompt = ?, chat_provider_id = ?, chat_model = ?, effort = ?, embedding_provider_id = ?,
    embedding_model = ?, workdir = ?, toolsets = ?, paused = ?
WHERE id = ?;

-- name: DeleteBot :execrows
DELETE FROM bots WHERE id = ?;
