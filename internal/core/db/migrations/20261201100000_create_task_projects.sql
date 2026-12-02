-- +goose Up
-- Additional editable projects of a task (the first project is tasks.workspace_id). Each one gets a worktree.
CREATE TABLE task_projects (
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    base_branch TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (task_id, workspace_id)
);

CREATE INDEX task_projects_workspace_id_idx ON task_projects (workspace_id);

-- +goose Down
DROP TABLE task_projects;
