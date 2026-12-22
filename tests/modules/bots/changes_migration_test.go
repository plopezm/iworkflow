package bots_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// TestMemoryMigrationDownAndUpKeepTheMemoriesAndTheirChanges: the change history and the learning counter are added by a
// migration of the bot's file with a working Down, and Up applies again after Down.
func TestMemoryMigrationDownAndUpKeepTheMemoriesAndTheirChanges(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	require.NoError(t, persistence.MigrateMemorySchema(ctx, handle))
	require.Equal(t, 1, tableCount(t, handle, "changes"))
	require.Equal(t, 1, tableCount(t, handle, "learning_state"))

	require.NoError(t, persistence.RollbackMemorySchema(ctx, handle))
	assert.Zero(t, tableCount(t, handle, "changes"), "Down drops the history")
	assert.Zero(t, tableCount(t, handle, "learning_state"), "Down drops the learning counter")

	require.NoError(t, persistence.MigrateMemorySchema(ctx, handle), "Up applies again after Down")
	assert.Equal(t, 1, tableCount(t, handle, "changes"))
}

// tableCount returns 1 when the table exists in the file, 0 otherwise.
func tableCount(t *testing.T, handle *sql.DB, name string) int {
	t.Helper()
	var found int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&found))
	return found
}
