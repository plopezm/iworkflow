package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/catalog"
)

// Spec model-catalog-snapshot S2/S3/S5: the screens list models from the stored snapshot and never run an agent.

type fakeSnapshots struct {
	snapshots map[models.AgentRuntime]models.ModelSnapshot
	finds     int
	findErr   error
}

func (f *fakeSnapshots) Find(_ context.Context, runtime models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	f.finds++
	if f.findErr != nil {
		return models.ModelSnapshot{}, false, f.findErr
	}
	snapshot, found := f.snapshots[runtime]
	return snapshot, found, nil
}

func (*fakeSnapshots) SaveSuccess(context.Context, models.AgentRuntime, string, []models.ModelRef, time.Time) error {
	return nil
}

func (*fakeSnapshots) Delete(context.Context, models.AgentRuntime) error {
	return nil
}

func (*fakeSnapshots) SaveFailure(context.Context, models.AgentRuntime, string, time.Time) error {
	return nil
}

type staticCatalog struct{ list []models.ModelRef }

func (s staticCatalog) List(context.Context, models.AgentRuntime) ([]models.ModelRef, error) {
	return s.list, nil
}

var (
	piList  = []models.ModelRef{{Provider: "a", Model: "m1"}}
	aliases = []models.ModelRef{{Provider: "anthropic", Model: "opus"}}
)

func newCatalog(snapshots map[models.AgentRuntime]models.ModelSnapshot) (*catalog.SnapshotModelCatalog, *fakeSnapshots) {
	repository := &fakeSnapshots{snapshots: snapshots}
	return catalog.NewSnapshotModelCatalog(
		repository,
		map[models.AgentRuntime]string{models.RuntimePi: "pi"},
		staticCatalog{list: aliases},
		models.RuntimeClaude,
	), repository
}

func TestListReturnsTheStoredModels(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Runtime: models.RuntimePi, Models: piList, Bin: "pi", FetchedAt: time.Now()},
	})

	list, err := adapter.List(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	assert.Equal(t, piList, list)
}

func TestListKeepsTheStoredModelsWhenTheLastRefreshFailed(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Models: piList, Bin: "pi", FetchedAt: time.Now(), LastError: "error de catálogo: boom"},
	})

	list, err := adapter.List(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	assert.Equal(t, piList, list)
}

func TestListBeforeTheFirstRefreshIsPending(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{})

	_, err := adapter.List(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrCatalogPending)
	require.ErrorIs(t, err, agenterrors.ErrCatalog)
}

func TestListWithOnlyAFailureReportsThatFailureWithoutRepeatingThePrefix(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Runtime: models.RuntimePi, LastError: "error de catálogo: tiempo de espera agotado listando modelos"},
	})

	_, err := adapter.List(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrCatalog)
	assert.EqualError(t, err, "error de catálogo: tiempo de espera agotado listando modelos")
}

func TestListOfAListingMadeByAnotherBinaryIsPending(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Models: piList, Bin: "/old/pi", FetchedAt: time.Now()},
	})

	_, err := adapter.List(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrCatalogPending)
}

func TestListOfARuntimeWithoutABinaryHasNoModels(t *testing.T) {
	adapter, repository := newCatalog(nil)

	list, err := adapter.List(context.Background(), models.RuntimeCursor)

	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
	assert.Zero(t, repository.finds)
}

func TestStaticRuntimesAreListedWithoutTheSnapshot(t *testing.T) {
	adapter, repository := newCatalog(nil)

	list, err := adapter.List(context.Background(), models.RuntimeClaude)

	require.NoError(t, err)
	assert.Equal(t, aliases, list)
	assert.Zero(t, repository.finds)
}

// Review finding R3-empty-success-pending: a refresh that succeeded with zero models is a real, empty list. Only a
// runtime that never listed is pending.
func TestListAfterASuccessfulRefreshWithZeroModelsIsEmptyNotPending(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Runtime: models.RuntimePi, Models: nil, Bin: "pi", FetchedAt: time.Now()},
	})

	list, err := adapter.List(context.Background(), models.RuntimePi)

	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
}

// Review finding R3-untested-find-error: a repository failure is the answer, not an empty or pending list.
func TestListPropagatesARepositoryFailure(t *testing.T) {
	adapter, repository := newCatalog(nil)
	repository.findErr = agenterrors.Repository(errors.New("database is locked"))

	_, err := adapter.List(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrRepository)
}

// The stored failure of a runtime that never listed is shown even when its executable changed since: there is no list
// to be stale, and the failure is the most useful answer.
func TestListOfAFailureWithoutModelsKeepsTheFailureWhenTheBinaryChanged(t *testing.T) {
	adapter, _ := newCatalog(map[models.AgentRuntime]models.ModelSnapshot{
		models.RuntimePi: {Runtime: models.RuntimePi, Bin: "/old/pi", LastError: "error de catálogo: boom"},
	})

	_, err := adapter.List(context.Background(), models.RuntimePi)

	require.ErrorIs(t, err, agenterrors.ErrCatalog)
	require.NotErrorIs(t, err, agenterrors.ErrCatalogPending)
}
