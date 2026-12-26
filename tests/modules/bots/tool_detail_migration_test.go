package bots_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// beforeToolDetail is the last migration before a pending request keeps the full text of what it will run.
const beforeToolDetail int64 = 20261225110000

// TestToolDetailUpgradeKeepsRowsAndBoundsTheStoredDetail: after the upgrade the old rows keep their values with an empty detail,
// a detail of the limit is stored, and a detail above the limit is refused by the table itself, in bytes (not characters).
func TestToolDetailUpgradeKeepsRowsAndBoundsTheStoredDetail(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolDetail)
	_, err := handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, created_at, summary)
			VALUES ('r-old', 'b1', 'tool', 'integrations:github.create_issue:owner/repo' || char(10) || 'args sha256=00', 1, 'Create issue');`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "detail"))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE id = 'r-old' AND summary = 'Create issue' AND detail = ''`),
		"old rows keep their values, with an empty detail")

	limit := strings.Repeat("a", 16<<10)
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, detail) VALUES ('r-fit', 'b1', 'tool', 't1', 2, ?)`, limit)
	assert.NoError(t, err, "a detail of exactly the limit is stored")

	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, detail) VALUES ('r-big', 'b1', 'tool', 't2', 3, ?)`, limit+"a")
	assert.Error(t, err, "a detail one byte over the limit is refused")

	multibyte := strings.Repeat("é", 8193) // 8193 characters, 16386 bytes: over the limit in bytes only
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, detail) VALUES ('r-multi', 'b1', 'tool', 't3', 4, ?)`, multibyte)
	assert.Error(t, err, "the limit counts bytes, so multi-byte text cannot exceed it")
}

// TestToolDetailDownDropsTheColumnAndKeepsTheRest: reverting this migration drops the detail column, keeps the rows, the summary
// and every index.
func TestToolDetailDownDropsTheColumnAndKeepsTheRest(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolDetail)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, created_at, decided_at, summary, detail)
			VALUES ('r-net', 'b1', 'net', 'https://x', 'deny', 1, 2, 'a summary', 'kept?');`)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, beforeToolDetail)
	require.NoError(t, err)

	assert.Equal(t, 0, columnCount(t, handle, "bot_permission_requests", "detail"), "Down drops the detail column")
	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "summary"), "the earlier summary column stays")
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE id = 'r-net' AND decision = 'deny' AND summary = 'a summary'`))
	for _, index := range permissionIndexes {
		assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '`+index+`'`), index)
	}
}

// TestToolDetailCanBeReappliedAfterDown: the reverted table takes the detail again, and it is bounded again.
func TestToolDetailCanBeReappliedAfterDown(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeToolDetail)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = provider.DownTo(ctx, beforeToolDetail)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "detail"), "the upgrade adds the detail again")
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at, detail) VALUES ('r-again', 'b1', 'tool', 't4', 5, ?)`, strings.Repeat("a", 16<<10+1))
	assert.Error(t, err, "the re-applied table still bounds the detail")
}
