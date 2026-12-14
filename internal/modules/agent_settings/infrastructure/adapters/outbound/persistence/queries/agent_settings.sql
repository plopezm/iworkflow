-- name: FindAgentSettings :one
SELECT id, model_provider, model_id, profile, thinking, runtime, memory_limit_mb, cpu_limit_percent, limits_disabled
FROM agent_settings
WHERE id = ?;

-- name: ChooseAgentRuntimeIfUnset :execrows
INSERT INTO agent_settings (id, runtime)
VALUES (?, ?)
ON CONFLICT (id) DO UPDATE SET runtime = excluded.runtime
WHERE agent_settings.runtime IS NULL;

-- name: ReplaceAgentSettings :exec
REPLACE INTO agent_settings (id, model_provider, model_id, profile, thinking, runtime, memory_limit_mb, cpu_limit_percent, limits_disabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);
