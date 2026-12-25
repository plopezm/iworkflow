-- +goose Up
-- The real path of the bot's directory when the bot was saved: the folder its configured path led to then. The file tools,
-- the bash sandbox, the skill runs and the run prompt use the directory only while its configured path still resolves to
-- exactly this path; a directory replaced by a link, moved or deleted grants nothing until the bot is saved again. The rows
-- that predate the column keep an empty path, which means no record yet: the first use records the directory.
ALTER TABLE bots ADD COLUMN workdir_real TEXT NOT NULL DEFAULT '' CHECK (workdir_real = '' OR (substr(workdir_real, 1, 1) = '/' AND length(CAST(workdir_real AS BLOB)) <= 4096));

-- +goose Down
-- The column goes; the bots and their directories stay as they were, without a recorded path.
ALTER TABLE bots DROP COLUMN workdir_real;
