-- name: SaveKnowledgeJob :exec
-- A source is pending once: saving it again while it is pending changes nothing.
INSERT INTO bot_knowledge_jobs (bot_id, locator, path) VALUES (?, ?, ?)
ON CONFLICT (bot_id, locator) DO NOTHING;

-- name: DeleteKnowledgeJob :exec
DELETE FROM bot_knowledge_jobs WHERE bot_id = ? AND locator = ?;

-- name: ListKnowledgeJobs :many
SELECT bot_id, locator, path FROM bot_knowledge_jobs ORDER BY locator, bot_id;
