package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// Spec model-catalog-snapshot S2/S3: the refresh is the only code that runs the CLI listing; a failed refresh keeps
// the last good list and records the error.

var refreshAt = time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)

func newRefresh(installed []models.AgentRuntime, fetcher *fakeFetcher, snapshots *fakeSnapshots) *application.RefreshModelCatalog {
	availability := &fakeAvailability{installed: map[models.AgentRuntime]bool{}}
	for _, runtime := range installed {
		availability.installed[runtime] = true
	}
	return application.NewRefreshModelCatalog(
		application.NewListRuntimes(availability), fetcher, snapshots, func() time.Time { return refreshAt })
}

func TestRefreshStoresTheListingOfEachInstalledRuntime(t *testing.T) {
	fetcher := &fakeFetcher{listings: map[models.AgentRuntime]models.ModelListing{
		models.RuntimePi:     {Models: []models.ModelRef{{Provider: "a", Model: "m1"}}, Bin: "pi"},
		models.RuntimeCursor: {Models: []models.ModelRef{{Provider: "b", Model: "m2"}}, Bin: "agent"},
	}}
	snapshots := newFakeSnapshots()

	newRefresh([]models.AgentRuntime{models.RuntimePi, models.RuntimeCursor}, fetcher, snapshots).Execute(context.Background())

	assert.ElementsMatch(t, []models.AgentRuntime{models.RuntimePi, models.RuntimeCursor}, fetcher.requests)
	pi := snapshots.snapshots[models.RuntimePi]
	assert.Equal(t, []models.ModelRef{{Provider: "a", Model: "m1"}}, pi.Models)
	assert.Equal(t, "pi", pi.Bin)
	assert.True(t, pi.FetchedAt.Equal(refreshAt))
	assert.Len(t, snapshots.snapshots, 2)
}

func TestRefreshSkipsRuntimesThatAreNotInstalled(t *testing.T) {
	fetcher := &fakeFetcher{}
	snapshots := newFakeSnapshots()

	newRefresh(nil, fetcher, snapshots).Execute(context.Background())

	assert.Empty(t, fetcher.requests)
	assert.Empty(t, snapshots.snapshots)
}

func TestRefreshKeepsTheLastGoodListWhenTheFetchFails(t *testing.T) {
	good := []models.ModelRef{{Provider: "a", Model: "m1"}}
	fetcher := &fakeFetcher{errs: map[models.AgentRuntime]error{
		models.RuntimePi: agenterrors.Catalog("tiempo de espera agotado listando modelos"),
	}}
	snapshots := newFakeSnapshots()
	require.NoError(t, snapshots.SaveSuccess(context.Background(), models.RuntimePi, "pi", good, refreshAt.Add(-time.Hour)))

	newRefresh([]models.AgentRuntime{models.RuntimePi}, fetcher, snapshots).Execute(context.Background())

	pi := snapshots.snapshots[models.RuntimePi]
	assert.Equal(t, good, pi.Models)
	assert.Equal(t, "error de catálogo: tiempo de espera agotado listando modelos", pi.LastError)
	assert.True(t, pi.LastErrorAt.Equal(refreshAt))
}

func TestRefreshOfOneRuntimeFailingDoesNotStopTheOthers(t *testing.T) {
	fetcher := &fakeFetcher{
		listings: map[models.AgentRuntime]models.ModelListing{models.RuntimeCursor: {Models: []models.ModelRef{{Provider: "b", Model: "m2"}}, Bin: "agent"}},
		errs:     map[models.AgentRuntime]error{models.RuntimePi: agenterrors.Catalog("boom")},
	}
	snapshots := newFakeSnapshots()

	newRefresh([]models.AgentRuntime{models.RuntimePi, models.RuntimeCursor}, fetcher, snapshots).Execute(context.Background())

	assert.Equal(t, "error de catálogo: boom", snapshots.snapshots[models.RuntimePi].LastError)
	assert.Len(t, snapshots.snapshots[models.RuntimeCursor].Models, 1)
}

func TestRefreshRuntimeFetchesOnlyThatRuntime(t *testing.T) {
	fetcher := &fakeFetcher{listings: map[models.AgentRuntime]models.ModelListing{
		models.RuntimePi: {Models: []models.ModelRef{{Provider: "a", Model: "m1"}}, Bin: "pi"},
	}}
	snapshots := newFakeSnapshots()

	newRefresh([]models.AgentRuntime{models.RuntimePi, models.RuntimeCursor}, fetcher, snapshots).
		ExecuteRuntime(context.Background(), models.RuntimePi)

	assert.Equal(t, []models.AgentRuntime{models.RuntimePi}, fetcher.requests)
	assert.Len(t, snapshots.snapshots, 1)
}
