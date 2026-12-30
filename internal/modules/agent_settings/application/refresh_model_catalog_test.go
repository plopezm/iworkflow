package application_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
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
	return newRefreshLogging(availability, fetcher, snapshots, slog.New(slog.DiscardHandler))
}

func newRefreshLogging(availability *fakeAvailability, fetcher *fakeFetcher, snapshots *fakeSnapshots, logger *slog.Logger) *application.RefreshModelCatalog {
	return application.NewRefreshModelCatalog(
		application.NewListRuntimes(availability), fetcher, snapshots, func() time.Time { return refreshAt }, logger)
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

// Review finding R3-missing-cancel-path-test: a cancelled context says nothing about the agent, so the snapshot stays
// as it is and no failure is recorded (this is what protects the snapshots during Shutdown).
func TestRefreshWithACancelledContextLeavesTheSnapshotUntouched(t *testing.T) {
	good := []models.ModelRef{{Provider: "a", Model: "m1"}}
	fetcher := &fakeFetcher{errs: map[models.AgentRuntime]error{models.RuntimePi: context.Canceled}}
	snapshots := newFakeSnapshots()
	require.NoError(t, snapshots.SaveSuccess(context.Background(), models.RuntimePi, "pi", good, refreshAt.Add(-time.Hour)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	newRefresh([]models.AgentRuntime{models.RuntimePi}, fetcher, snapshots).Execute(ctx)

	pi := snapshots.snapshots[models.RuntimePi]
	assert.Equal(t, good, pi.Models)
	assert.Empty(t, pi.LastError)
	assert.True(t, pi.LastErrorAt.IsZero())
}

// Review findings R4-001 / R3-store-errors-silently-dropped: a store that cannot save is reported in the log, with the
// runtime and the cause, instead of leaving the catalog stale with no trace.
func TestRefreshLogsWhenTheSnapshotCannotBeSaved(t *testing.T) {
	tests := []struct {
		name      string
		fetcher   *fakeFetcher
		snapshots *fakeSnapshots
		cause     string
	}{
		{
			name: "success",
			fetcher: &fakeFetcher{listings: map[models.AgentRuntime]models.ModelListing{
				models.RuntimePi: {Models: []models.ModelRef{{Provider: "a", Model: "m1"}}, Bin: "pi"},
			}},
			snapshots: &fakeSnapshots{snapshots: map[models.AgentRuntime]models.ModelSnapshot{}, saveErr: errors.New("disk full")},
			cause:     "disk full",
		},
		{
			name:      "failure",
			fetcher:   &fakeFetcher{errs: map[models.AgentRuntime]error{models.RuntimePi: agenterrors.Catalog("boom")}},
			snapshots: &fakeSnapshots{snapshots: map[models.AgentRuntime]models.ModelSnapshot{}, failErr: errors.New("database is locked")},
			cause:     "database is locked",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			availability := &fakeAvailability{installed: map[models.AgentRuntime]bool{models.RuntimePi: true}}

			newRefreshLogging(availability, tc.fetcher, tc.snapshots, logger).Execute(context.Background())

			assert.Contains(t, logs.String(), "level=WARN")
			assert.Contains(t, logs.String(), "runtime=pi")
			assert.Contains(t, logs.String(), tc.cause)
		})
	}
}
