package summaries_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
)

// Version of the migration that precedes create_task_key_points (20261201110000).
const keyPointsPreviousVersion int64 = 20261201110000

// The key points migration must revert and re-apply on its own, without touching the older schema.
func TestKeyPointsMigrationDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	require.Equal(t, 1, tableCount(t, handle, "task_key_points"), "Up must create the table")

	_, err = provider.DownTo(ctx, keyPointsPreviousVersion)
	require.NoError(t, err)
	require.Equal(t, 0, tableCount(t, handle, "task_key_points"), "Down must drop the table")
	require.Equal(t, 1, tableCount(t, handle, "task_projects"), "Down must not touch older tables")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, tableCount(t, handle, "task_key_points"), "Up must create the table again")
}

func tableCount(t *testing.T, handle *sql.DB, name string) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count))
	return count
}
