package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
)

// Version of the migration that precedes add_task_result_pending (20261224110000, add_task_node_id).
const resultPendingPreviousVersion int64 = 20261224110000

// taskColumnCount returns 1 when the tasks table has the column, 0 when it does not.
func taskColumnCount(t *testing.T, handle *sql.DB, column string) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow("SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = ?", column).Scan(&count))
	return count
}

// The pending result column must revert and re-apply on its own, without touching the older schema.
func TestTaskResultPendingMigrationDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	require.Equal(t, 1, taskColumnCount(t, handle, "result_pending_since"), "Up must add the column")

	_, err = provider.DownTo(ctx, resultPendingPreviousVersion)
	require.NoError(t, err)
	require.Equal(t, 0, taskColumnCount(t, handle, "result_pending_since"), "Down must drop the column")
	require.Equal(t, 1, taskColumnCount(t, handle, "node_id"), "Down must not touch the older column")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, taskColumnCount(t, handle, "result_pending_since"), "Up must add the column again")
}
