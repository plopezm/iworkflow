package bots_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// beforeToolApproval is the last migration before the guard learned the tool action and the request summary.
const beforeToolApproval int64 = 20261224210000

// columnCount returns 1 when the table has the column, 0 when it does not.
func columnCount(t *testing.T, handle *sql.DB, table string, column string) int {
	t.Helper()
	return countRows(t, handle, "SELECT COUNT(*) FROM pragma_table_info('"+table+"') WHERE name = '"+column+"'")
}

// TestToolApprovalUpgradeKeepsRowsAndAcceptsToolRequests: after the upgrade the existing rows keep their values (the summary
// is empty for them), the tool action is accepted in both tables, and an unknown action is still refused.
func TestToolApprovalUpgradeKeepsRowsAndAcceptsToolRequests(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolApproval)
	_, err := handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, decided_by, created_at, decided_at)
			VALUES ('r-net', 'b1', 'net', 'https://x', 'allow_always', 'user', 1, 2),
			       ('r-open', 'b1', 'read', '/a', '', '', 3, 0);
		INSERT INTO bot_permission_grants (id, actor, action, target, once, decided_by, created_at)
			VALUES ('g-exec', 'b1', 'exec', 'ls', 0, 'user', 4);`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE id = 'r-net' AND decision = 'allow_always' AND decided_by = 'user' AND summary = ''`), "old rows keep their values, with an empty summary")
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE id = 'g-exec'`))
	for _, index := range permissionIndexes {
		assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '`+index+`'`), index)
	}

	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, summary) VALUES ('r-tool', 'b1', 'tool', 'integrations:github.create_issue:owner/repo', 6, 'Create issue')`)
	assert.NoError(t, err, "the upgraded requests table accepts the tool action")
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_grants (id, actor, action, target, once, created_at) VALUES ('g-tool', 'b1', 'tool', 'integrations:github.create_issue:owner/repo', 0, 7)`)
	assert.NoError(t, err, "the upgraded grants table accepts the tool action")
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at) VALUES ('r-bad', 'b1', 'bogus', 't', 8)`)
	assert.Error(t, err, "the upgraded table still refuses unknown actions")
}

// TestToolApprovalDownRemovesToolRowsAndKeepsTheRest: reverting the upgrade removes the tool rows, keeps every other row and
// index, drops the summary column, and the tables refuse the tool action again.
func TestToolApprovalDownRemovesToolRowsAndKeepsTheRest(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolApproval)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, created_at, decided_at)
			VALUES ('r-net', 'b1', 'net', 'https://x', 'deny', 1, 2);
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, created_at, summary)
			VALUES ('r-tool', 'b1', 'tool', 'integrations:github.create_issue:owner/repo' || char(10) || 'args sha256=00', '', 2, 'Create issue');
		INSERT INTO bot_permission_grants (id, actor, action, target, once, created_at)
			VALUES ('g-exec', 'b1', 'exec', 'ls', 0, 3),
			       ('g-tool', 'b1', 'tool', 'integrations:github.create_issue:owner/repo', 1, 4);`)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, beforeToolApproval)
	require.NoError(t, err)

	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE id = 'r-net' AND decision = 'deny'`))
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE action = 'tool'`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE id = 'g-exec'`))
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE action = 'tool'`))
	assert.Equal(t, 0, columnCount(t, handle, "bot_permission_requests", "summary"), "Down drops the summary column")
	assert.Equal(t, 0, columnCount(t, handle, "bot_permission_requests", "notified_at"), "Down drops the notice column")
	for _, index := range permissionIndexes {
		assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '`+index+`'`), index)
	}
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at) VALUES ('r-x', 'b1', 'tool', 'integrations:github.create_issue:owner/repo' || char(10) || 'args sha256=00', 5)`)
	assert.Error(t, err, "the reverted table refuses the tool action again")
}

// TestToolApprovalCanBeReappliedAfterDown: the reverted tables take the upgrade again, and the rows written in between keep
// their values through both directions.
func TestToolApprovalCanBeReappliedAfterDown(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolApproval)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, summary) VALUES ('r-tool', 'b1', 'tool', 'integrations:github.create_issue:owner/repo' || char(10) || 'args sha256=00', 1, 'Create issue')`)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, beforeToolApproval)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "summary"), "the upgrade adds the summary again")
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE action = 'tool'`), "the tool rows went with the first Down")
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, summary) VALUES ('r-tool-2', 'b1', 'tool', 'integrations:github.create_issue:owner/repo' || char(10) || 'args sha256=00', 2, 'Create issue')`)
	assert.NoError(t, err, "the re-applied table accepts the tool action")
}
