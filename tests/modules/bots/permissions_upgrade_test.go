package bots_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
)

// beforeHTTPRequestAction is the last migration before the guard learned the http_request action.
const beforeHTTPRequestAction int64 = 20261224190000

// permissionIndexes are the indexes of the permission tables, which the rebuild must recreate.
var permissionIndexes = []string{
	"idx_bot_permission_grants_actor",
	"idx_bot_permission_requests_key",
	"idx_bot_permission_requests_open",
}

// openPermissionDB opens an empty database and migrates it up to version, through the same embedded migrations as the app.
func openPermissionDB(t *testing.T, version int64) (*sql.DB, *goose.Provider) {
	t.Helper()
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, handle.Close()) })
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, version)
	require.NoError(t, err)
	return handle, provider
}

// countRows counts the rows a query returns for one permission table.
func countRows(t *testing.T, handle *sql.DB, query string) int {
	t.Helper()
	var n int
	require.NoError(t, handle.QueryRowContext(context.Background(), query).Scan(&n))
	return n
}

// TestPermissionTablesUpgradeKeepsTheirRows: a database with requests and grants of the existing actions keeps every row,
// with its values, and its indexes after the upgrade; afterwards the http_request action is accepted.
func TestPermissionTablesUpgradeKeepsTheirRows(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeHTTPRequestAction)
	_, err := handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, decided_by, created_at, decided_at)
			VALUES ('r-net', 'b1', 'net', 'https://x', 'allow_always', 'user', 1, 2),
			       ('r-open', 'b1', 'read', '/a', '', '', 3, 0);
		INSERT INTO bot_permission_grants (id, actor, action, target, once, decided_by, created_at)
			VALUES ('g-exec', 'b1', 'exec', 'ls', 0, 'user', 4),
			       ('g-once', 'b1', 'write', '/w', 1, 'user', 5);`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	var decision, decidedBy string
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT decision, decided_by FROM bot_permission_requests WHERE id = 'r-net'`).Scan(&decision, &decidedBy))
	assert.Equal(t, "allow_always", decision)
	assert.Equal(t, "user", decidedBy)
	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests`))
	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE once = 1 AND action = 'write'`))
	for _, index := range permissionIndexes {
		assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '`+index+`'`), index)
	}

	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at) VALUES ('r-http', 'b1', 'http_request', 'POST https://a/x', 6)`)
	assert.NoError(t, err, "the upgraded table accepts http_request")
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at) VALUES ('r-bad', 'b1', 'bogus', 't', 7)`)
	assert.Error(t, err, "the upgraded table still refuses unknown actions")
}

// TestPermissionTablesDownRemovesHTTPRequestRowsAndKeepsTheRest: reverting the upgrade removes the http_request rows,
// keeps every other row and index, and leaves the tables as they were before the upgrade.
func TestPermissionTablesDownRemovesHTTPRequestRowsAndKeepsTheRest(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeHTTPRequestAction)
	_, err := provider.Up(ctx)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `
		INSERT INTO bot_permission_requests (id, actor, action, target, decision, created_at, decided_at)
			VALUES ('r-net', 'b1', 'net', 'https://x', 'deny', 1, 2),
			       ('r-http', 'b1', 'http_request', 'GET https://a/x', '', 2, 0);
		INSERT INTO bot_permission_grants (id, actor, action, target, once, created_at)
			VALUES ('g-exec', 'b1', 'exec', 'ls', 0, 3),
			       ('g-http', 'b1', 'http_request', 'POST https://a/y', 0, 4);`)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, beforeHTTPRequestAction)
	require.NoError(t, err)

	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE id = 'r-net' AND decision = 'deny'`))
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_requests WHERE action = 'http_request'`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE id = 'g-exec'`))
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM bot_permission_grants WHERE action = 'http_request'`))
	for _, index := range permissionIndexes {
		assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '`+index+`'`), index)
	}
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_permission_requests (id, actor, action, target, created_at) VALUES ('r-x', 'b1', 'http_request', 'GET https://a/z', 5)`)
	assert.Error(t, err, "the reverted table refuses http_request again")
}
