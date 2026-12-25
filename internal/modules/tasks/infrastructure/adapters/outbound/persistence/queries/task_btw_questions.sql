-- name: InsertBtwQuestion :exec
INSERT INTO task_btw_questions (id, task_id, conversation_id, question, answer, status, error, asked_at, ended_at)
VALUES (sqlc.arg(id), sqlc.arg(task_id), sqlc.arg(conversation_id), sqlc.arg(question), '', sqlc.arg(status), NULL, sqlc.arg(asked_at), NULL);

-- name: FinishBtwQuestion :execrows
UPDATE task_btw_questions
SET status = sqlc.arg(status), answer = sqlc.arg(answer), error = sqlc.narg(error), ended_at = sqlc.arg(ended_at)
WHERE id = sqlc.arg(id) AND status = 'streaming';

-- name: ListBtwQuestionsByTask :many
SELECT seq, id, task_id, conversation_id, question, answer, status, error, asked_at, ended_at
FROM task_btw_questions
WHERE task_id = sqlc.arg(task_id)
ORDER BY seq DESC;

-- name: ListBtwQuestionsByConversation :many
SELECT seq, id, task_id, conversation_id, question, answer, status, error, asked_at, ended_at
FROM task_btw_questions
WHERE task_id = sqlc.arg(task_id) AND conversation_id = sqlc.arg(conversation_id)
ORDER BY seq ASC;

-- name: FailStreamingBtwQuestions :execrows
UPDATE task_btw_questions
SET status = 'failed', error = sqlc.arg(error), ended_at = sqlc.arg(ended_at)
WHERE status = 'streaming';

-- name: DeleteBtwQuestionsByTask :exec
DELETE FROM task_btw_questions
WHERE task_id = sqlc.arg(task_id);
