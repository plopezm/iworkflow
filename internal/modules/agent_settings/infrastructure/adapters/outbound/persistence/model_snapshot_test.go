package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence"
)

// Spec model-catalog-snapshot S1/S3/S5: the last good model list of a runtime, when it was fetched, the last error and
// the binary that produced the list are stored per runtime and survive reopening the adapter.

var (
	snapshotAt   = time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)
	snapshotList = []models.ModelRef{{Provider: "anthropic", Model: "opus"}, {Provider: "openai", Model: "gpt"}}
)

func TestSnapshotOfAnUnknownRuntimeIsNotFound(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))

	_, found, err := adapter.Find(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	assert.False(t, found)
}

func TestSaveSuccessStoresTheListTheBinaryAndTheTime(t *testing.T) {
	db := dbtest.New(t)
	adapter := persistence.NewModelSnapshotRepositoryAdapter(db)
	require.NoError(t, adapter.SaveSuccess(context.Background(), models.RuntimePi, "pi", snapshotList, snapshotAt))

	reopened := persistence.NewModelSnapshotRepositoryAdapter(db)
	snapshot, found, err := reopened.Find(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, models.RuntimePi, snapshot.Runtime)
	assert.Equal(t, snapshotList, snapshot.Models)
	assert.Equal(t, "pi", snapshot.Bin)
	assert.True(t, snapshot.FetchedAt.Equal(snapshotAt))
	assert.Empty(t, snapshot.LastError)
	assert.True(t, snapshot.LastErrorAt.IsZero())
}

func TestSaveFailureKeepsTheLastGoodListAndRecordsTheError(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimePi, "pi", snapshotList, snapshotAt))
	failedAt := snapshotAt.Add(time.Minute)

	require.NoError(t, adapter.SaveFailure(ctx, models.RuntimePi, "tiempo de espera agotado listando modelos", failedAt))

	snapshot, found, err := adapter.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, snapshotList, snapshot.Models)
	assert.Equal(t, "pi", snapshot.Bin)
	assert.True(t, snapshot.FetchedAt.Equal(snapshotAt))
	assert.Equal(t, "tiempo de espera agotado listando modelos", snapshot.LastError)
	assert.True(t, snapshot.LastErrorAt.Equal(failedAt))
}

func TestSaveFailureWithoutAGoodListStoresAnEmptySnapshot(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()

	require.NoError(t, adapter.SaveFailure(ctx, models.RuntimePi, "boom", snapshotAt))

	snapshot, found, err := adapter.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	require.True(t, found)
	assert.Empty(t, snapshot.Models)
	assert.True(t, snapshot.FetchedAt.IsZero())
	assert.Equal(t, "boom", snapshot.LastError)
}

func TestSaveSuccessClearsThePreviousError(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, adapter.SaveFailure(ctx, models.RuntimePi, "boom", snapshotAt))

	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimePi, "pi", snapshotList, snapshotAt.Add(time.Minute)))

	snapshot, _, err := adapter.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	assert.Empty(t, snapshot.LastError)
	assert.True(t, snapshot.LastErrorAt.IsZero())
	assert.Equal(t, snapshotList, snapshot.Models)
}

func TestSnapshotsOfDifferentRuntimesAreIndependent(t *testing.T) {
	adapter := persistence.NewModelSnapshotRepositoryAdapter(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimePi, "pi", snapshotList, snapshotAt))
	require.NoError(t, adapter.SaveSuccess(ctx, models.RuntimeCursor, "agent", snapshotList[:1], snapshotAt))

	pi, _, err := adapter.Find(ctx, models.RuntimePi)
	require.NoError(t, err)
	cursor, _, err := adapter.Find(ctx, models.RuntimeCursor)
	require.NoError(t, err)

	assert.Len(t, pi.Models, 2)
	assert.Len(t, cursor.Models, 1)
}

// Review finding R3-001: a stored row that cannot be decoded is an error, never a miss and never a partial snapshot.
func TestFindOfACorruptRowIsAnErrorAndNotAMiss(t *testing.T) {
	tests := []struct {
		name   string
		models string
		at     any
	}{
		{name: "models that are not JSON", models: "not json", at: snapshotAt.Format(time.RFC3339Nano)},
		{name: "a time that does not parse", models: "[]", at: "yesterday"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := dbtest.New(t)
			_, err := db.ExecContext(context.Background(),
				"INSERT INTO agent_model_catalog (runtime, bin, models, fetched_at) VALUES ('pi', 'pi', ?, ?)", tc.models, tc.at)
			require.NoError(t, err)

			_, found, err := persistence.NewModelSnapshotRepositoryAdapter(db).Find(context.Background(), models.RuntimePi)

			require.ErrorIs(t, err, agenterrors.ErrRepository)
			assert.False(t, found)
		})
	}
}
