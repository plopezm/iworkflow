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

// TestWorkspaceAccessRoundTripsAndReplaces: the assignments of a bot are stored by id and mode, listed in id order, and a
// replace swaps the whole list.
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
		workspaceAccess(t, "ws-b", true), workspaceAccess(t, "ws-a", false),
	}))
	listed, err := store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{workspaceAccess(t, "ws-a", false), workspaceAccess(t, "ws-b", true)}, listed,
		"the modes survive the round trip and the list is in id order")

	require.NoError(t, store.ReplaceWorkspaceAccess(ctx, "b1", []models.WorkspaceAccess{workspaceAccess(t, "ws-c", true)}))
	listed, err = store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, []models.WorkspaceAccess{workspaceAccess(t, "ws-c", true)}, listed, "a replace removes the assignments it does not keep")
}

func TestReplaceWorkspaceAccessNeedsAnExistingBot(t *testing.T) {
	store := persistence.NewWorkspaceAccess(dbtest.New(t))
	err := store.ReplaceWorkspaceAccess(context.Background(), "nope", []models.WorkspaceAccess{workspaceAccess(t, "ws-a", false)})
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
	require.NoError(t, store.ReplaceWorkspaceAccess(ctx, "b1", []models.WorkspaceAccess{workspaceAccess(t, "ws-a", true)}))

	require.NoError(t, repo.DeleteBot(ctx, "b1"))
	require.NoError(t, repo.SaveBot(ctx, newBot(t, "b1", models.ModelRef{ProviderID: "p1", Model: "m"}, models.ModelRef{})))

	listed, err := store.ListWorkspaceAccess(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, listed)
}
