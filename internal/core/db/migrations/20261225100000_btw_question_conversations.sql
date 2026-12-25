-- +goose Up
-- A btw window is a conversation: its first question names it (conversation_id is that question's id), and each follow-up
-- asked in the window carries the same id. Questions stored before this migration are one-question conversations.
ALTER TABLE task_btw_questions ADD COLUMN conversation_id TEXT NOT NULL DEFAULT '';
UPDATE task_btw_questions SET conversation_id = id;
CREATE INDEX task_btw_questions_conversation_seq_idx ON task_btw_questions (task_id, conversation_id, seq);

-- +goose Down
DROP INDEX task_btw_questions_conversation_seq_idx;
ALTER TABLE task_btw_questions DROP COLUMN conversation_id;
