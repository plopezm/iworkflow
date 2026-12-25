package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// Undoing the removal of a source that was added again since would record it twice, so the undo is refused.
func TestUndoingTheRemovalOfASourceAddedAgainIsRefused(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	write, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeText, "Notes", "alpha note")
	require.NoError(t, err)
	_, err = uses.Remove.Execute(ctx, "vec", write.Source.ID())
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	removal := store.changes[len(store.changes)-1]
	_, err = uses.Ingest.Execute(ctx, "vec", models.KnowledgeText, "Notes", "alpha note again")
	require.NoError(t, err)

	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", removal.ID())

	require.ErrorIs(t, err, berrors.ErrInvalidChange)
	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	assert.Len(t, listed, 1, "the source is recorded once")
}
