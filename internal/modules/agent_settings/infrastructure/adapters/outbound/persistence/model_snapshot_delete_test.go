package persistence_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence"
)

// Spec model-catalog-snapshot (not installed): deleting the snapshot of a runtime removes only its row, and deleting a
// runtime with no snapshot is not an error.
func TestDeleteRemovesTheSnapshotOfOneRuntimeOnly(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimePi, "pi", snapshotList, snapshotAt))
	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimeClaude, "claude", snapshotList, snapshotAt))

	require.NoError(t, adapter.Delete(ctx, models.RuntimePi))

	_, found, err := adapter.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	assert.False(t, found, "the snapshot of the deleted runtime is gone")
	_, found, err = adapter.Find(ctx, models.RuntimeClaude)
	require.NoError(t, err)
	assert.True(t, found, "the snapshot of another runtime stays")
}

func TestDeleteOfARuntimeWithoutSnapshotIsNotAnError(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))

	require.NoError(t, adapter.Delete(context.Background(), models.RuntimePi))
}
