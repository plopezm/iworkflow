package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

func workspaceAccess(t *testing.T, id string, write bool) models.WorkspaceAccess {
	t.Helper()
	access, err := models.NewWorkspaceAccess(id, write)
	require.NoError(t, err)
	return access
}

// boundAccess is an assignment with the real path it was made at.
func boundAccess(t *testing.T, id string, write bool, realPath string) models.WorkspaceAccess {
	t.Helper()
	access, err := workspaceAccess(t, id, write).BoundTo(realPath)
	require.NoError(t, err)
	return access
}

// TestWorkspaceAccessRoundTripsAndReplaces: the assignments of a bot are stored by id, mode and the real path recorded when they
// were made. They are listed in id order, and a replace swaps the whole list.
func TestWorkspaceAccessRoundTripsAndReplaces(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "sk-1")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "b1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))
	store := persistence.NewWorkspaceAccess(db)

	before, err := store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, before, "a new bot sees no workspace")

	require.NoError(t, store.ReplaceWorkspaceAccess(ctx, "b1", []models.WorkspaceAccess{
		boundAccess(t, "ws-b", true, "/home/u/b"), boundAccess(t, "ws-a", false, "/home/u/a"),
	}))
	listed, err := store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{boundAccess(t, "ws-a", false, "/home/u/a"), boundAccess(t, "ws-b", true, "/home/u/b")}, listed,
		"the modes and the recorded real paths survive the round trip, and the list is in id order")

	require.NoError(t, store.ReplaceWorkspaceAccess(ctx, "b1", []models.WorkspaceAccess{boundAccess(t, "ws-c", true, "/home/u/c")}))
	listed, err = store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{boundAccess(t, "ws-c", true, "/home/u/c")}, listed, "a replace removes the assignments it does not keep")
}

// TestWorkspaceAccessRowWithoutARealPathReadsUnbound: a row written before the real path was recorded has an empty path, so it
// reads as an assignment with no path. It grants nothing until the user assigns it again.
func TestWorkspaceAccessRowWithoutARealPathReadsUnbound(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "sk-1")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "b1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))
	_, err := db.ExecContext(ctx, `INSERT INTO bot_workspace_access (bot_id, workspace_id, write) VALUES ('b1', 'ws-old', 1)`)
	require.NoError(t, err)

	listed, err := persistence.NewWorkspaceAccess(db).ListWorkspaceAccess(ctx, "b1")

	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{workspaceAccess(t, "ws-old", true)}, listed)
	assert.Empty(t, listed[0].RealPath())
}

func TestReplaceWorkspaceAccessNeedsAnExistingBot(t *testing.T) {
	store := persistence.NewWorkspaceAccess(dbtest.New(t))
	err := store.ReplaceWorkspaceAccess(context.Background(), "nope", []models.WorkspaceAccess{boundAccess(t, "ws-a", false, "/home/u/a")})
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
}

// TestDeletingABotRemovesItsWorkspaceAccess: the assignments go with the bot, so a bot created later under the same id does
// not inherit them.
func TestDeletingABotRemovesItsWorkspaceAccess(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	require.NoError(t, repo.SaveProvider(ctx, newProvider(t, "p1", models.KindOpenAI, "sk-1")))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "b1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))
	store := persistence.NewWorkspaceAccess(db)
	require.NoError(t, store.ReplaceWorkspaceAccess(ctx, "b1", []models.WorkspaceAccess{boundAccess(t, "ws-a", true, "/home/u/a")}))

	require.NoError(t, repo.DeleteBot(ctx, "b1"))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "b1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))

	listed, err := store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, listed)
}
