-- name: FindModelSnapshot :one
SELECT runtime, bin, models, fetched_at, last_error, last_error_at
FROM agent_model_catalog
WHERE runtime = ?;

-- name: SaveModelSnapshotSuccess :exec
INSERT INTO agent_model_catalog (runtime, bin, models, fetched_at, last_error, last_error_at)
VALUES (?, ?, ?, ?, '', NULL)
ON CONFLICT (runtime) DO UPDATE SET
    bin = excluded.bin,
    models = excluded.models,
    fetched_at = excluded.fetched_at,
    last_error = '',
    last_error_at = NULL;

-- name: SaveModelSnapshotFailure :exec
INSERT INTO agent_model_catalog (runtime, last_error, last_error_at)
VALUES (?, ?, ?)
ON CONFLICT (runtime) DO UPDATE SET
    last_error = excluded.last_error,
    last_error_at = excluded.last_error_at;

-- name: DeleteModelSnapshot :exec
DELETE FROM agent_model_catalog
WHERE runtime = ?;
