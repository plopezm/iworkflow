-- +goose Up
-- The real path each assigned workspace had when the user assigned it. A grant needs the workspace to still resolve to this exact
-- path on every use: a folder replaced by a link, moved or deleted grants nothing until the user assigns it again. The rows that
-- predate the column keep an empty path, which grants nothing. The path is an absolute path; the check bounds its size.
ALTER TABLE bot_workspace_access ADD COLUMN real_path TEXT NOT NULL DEFAULT '' CHECK (real_path = '' OR (substr(real_path, 1, 1) = '/' AND length(CAST(real_path AS BLOB)) <= 4096));

-- +goose Down
-- The column goes; the assignments stay as they were, without a recorded path.
ALTER TABLE bot_workspace_access DROP COLUMN real_path;
