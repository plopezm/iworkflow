package bots_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// scheduleTables are the tables the schedules migration creates.
var scheduleTables = []string{"bot_schedules", "bot_schedule_runs", "bot_notifications"}

// countTables returns how many of the schedule tables exist.
func countTables(t *testing.T, handle *sql.DB) int {
	t.Helper()
	count := 0
	for _, name := range scheduleTables {
		var found int
		require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&found))
		count += found
	}
	return count
}

// TestScheduleMigrationStepsBackAndForwardKeepingBots: the schedules migration has a working Down and Up, and stepping it
// back leaves the bots alone.
func TestScheduleMigrationStepsBackAndForwardKeepingBots(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	provider, err := models.NewProvider("p1", "Provider", models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", "")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	bot, err := models.NewBot("alpha", models.BotSpec{
		Name: "Alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha",
	})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	assert.Equal(t, len(scheduleTables), countTables(t, handle))

	files, err := db.MigrationsFS()
	require.NoError(t, err)
	goosePlan, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	_, err = goosePlan.DownTo(ctx, 20261221100000)
	require.NoError(t, err)
	assert.Zero(t, countTables(t, handle), "the schedule tables are gone after Down")
	var bots int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM bots`).Scan(&bots))
	assert.Equal(t, 1, bots, "stepping the schedules back keeps the bots")

	_, err = goosePlan.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, len(scheduleTables), countTables(t, handle))
	require.NoError(t, repo.SaveNotification(ctx, mustNotification(t, "n1", "alpha")), "the redone tables accept rows")
}

// mustNotification builds a notification for the migration test.
func mustNotification(t *testing.T, id string, botID string) models.Notification {
	t.Helper()
	note, err := models.NewNotification(id, botID, "Title", "Body", schNow(t))
	require.NoError(t, err)
	return note
}
