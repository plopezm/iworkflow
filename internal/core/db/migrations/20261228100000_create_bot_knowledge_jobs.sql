-- +goose Up
-- The knowledge sources whose ingest has not finished. A row is written when the ingest starts and removed when it ends; an
-- ingest the app stops keeps its row, so the next start resumes it. Removing the bot removes its rows.
CREATE TABLE bot_knowledge_jobs (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    locator TEXT NOT NULL,
    path TEXT NOT NULL,
    PRIMARY KEY (bot_id, locator)
);

-- +goose Down
DROP TABLE bot_knowledge_jobs;
