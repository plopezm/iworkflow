-- +goose Up
ALTER TABLE jira_issues ADD COLUMN parent_key TEXT;

CREATE INDEX jira_issues_parent_key_idx ON jira_issues (parent_key);

-- +goose Down
DROP INDEX jira_issues_parent_key_idx;
ALTER TABLE jira_issues DROP COLUMN parent_key;
