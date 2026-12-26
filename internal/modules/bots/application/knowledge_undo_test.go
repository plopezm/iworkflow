package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// Redoing the removal of a web source (undoing the undo of its removal) removes it again, and undoing that removal brings it
// back with its web origin: the address it was read from is the source again.
func TestRedoingTheRemovalOfAWebSourceKeepsItsWebOrigin(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	const address = "https://docs.example.com/guide"
	write, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeURL, address, "alpha guide")
	require.NoError(t, err)
	_, err = uses.Remove.Execute(ctx, "vec", write.Source.ID())
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	removal := store.changes[len(store.changes)-1]
	undo, err := application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", removal.ID())
	require.NoError(t, err)

	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", undo.ID())
	require.NoError(t, err)
	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	require.Empty(t, listed, "the redo removes the source again")

	redo := store.changes[len(store.changes)-1]
	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", redo.ID())
	require.NoError(t, err)
	listed, err = uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	require.Len(t, listed, 1, "the source comes back after the second undo")
	assert.Equal(t, models.KnowledgeURL, listed[0].Kind(), "the web origin is kept")
	assert.Equal(t, address, listed[0].Locator(), "the address the page was read from is kept")
}

// A file of a folder that a re-add of the folder removed cannot be undone on its own, and the refusal does not say the folder
// was removed: the folder was added again, and its files are read again from it. The fake keeps no folder files, so the
// removal is recorded directly as a change with the snapshot the re-add writes (see deleteFolderFiles).
func TestUndoingAFolderFileReplacedByAReAddIsNotReportedAsARemovedFolder(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	_, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeText, "Notes", "alpha note")
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	const snapshot = `{"id":"file-memory-1","content":"beta second","created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-01T10:00:00Z","folder_file":true}`
	removal, err := models.RestoreChange(models.ChangeSpec{
		ID: "change-folder-file-1", Entity: models.EntityMemory, Key: "file-memory-1", Action: models.ActionDelete,
		Actor: models.ActorUser, Before: snapshot,
	}, "", time.Now())
	require.NoError(t, err)
	store.changes = append(store.changes, removal)

	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", removal.ID())
	require.ErrorIs(t, err, berrors.ErrInvalidChange)
	assert.NotContains(t, err.Error(), "removed for good", "the folder was added again, not removed")
	assert.NotContains(t, err.Error(), "folder is removed", "the folder was added again, not removed")
	assert.NotContains(t, err.Error(), "add the folder again", "the folder is not what the user must add again")
}
