-- name: InsertSkill :execrows
INSERT INTO skills (name, description, kind, instructions, command, input_schema, timeout_seconds, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (name) DO NOTHING;

-- name: UpdateSkill :execrows
UPDATE skills SET description = ?, kind = ?, instructions = ?, command = ?, input_schema = ?, timeout_seconds = ?, updated_at = ?
WHERE name = ?;

-- name: GetSkill :one
SELECT name, description, kind, instructions, command, input_schema, timeout_seconds, updated_at FROM skills WHERE name = ?;

-- name: ListSkills :many
SELECT name, description, kind, instructions, command, input_schema, timeout_seconds, updated_at FROM skills ORDER BY name;

-- name: DeleteSkill :execrows
DELETE FROM skills WHERE name = ?;
