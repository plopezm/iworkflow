package inbound

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/presentation/state"
)

// failingCatalog stands for a workspace registry that cannot be read.
type failingCatalog struct{}

func (failingCatalog) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	return nil, errors.New("workspace registry down")
}

// A refused save whose workspace boxes cannot be read shows no editor: a form without the boxes would send an empty assignment
// on resubmit, and that would clear every workspace of the bot.
func TestRefusedSaveShowsNoEditorWhenTheWorkspacesCannotBeRead(t *testing.T) {
	ctx := context.Background()
	access := []models.WorkspaceAccess{}
	failing := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Catalog: failingCatalog{}})
	var editor state.BotForm
	assert.Error(t, (&Handlers{uc: UseCases{Workspaces: failing}}).failedSaveEditor(ctx, &editor, access),
		"the failure is reported, so the editor is not shown")

	working := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{Catalog: oneWorkspace{}})
	var shown state.BotForm
	require.NoError(t, (&Handlers{uc: UseCases{Workspaces: working}}).failedSaveEditor(ctx, &shown, access))
	assert.Len(t, shown.Workspaces, 1, "with the registry readable, the boxes are filled")
}

// When the bot was saved and its workspaces were not, the failure says so, so the user knows which part to save again.
func TestSaveFailureSaysWhichPartWasSaved(t *testing.T) {
	cause := errors.New("disk full")
	assert.Equal(t, "disk full", failureOfSave(context.Background(), false, cause))
	assert.Equal(t, "the bot was saved, but its workspaces were not saved: disk full", failureOfSave(context.Background(), true, cause))
}
