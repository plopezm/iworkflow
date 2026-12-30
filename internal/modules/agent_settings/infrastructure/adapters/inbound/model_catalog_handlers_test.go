package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/agent_settings/application"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/catalog"
)

// memSnapshots is an in-memory ModelSnapshotRepositoryPort.
type memSnapshots struct {
	mu        sync.Mutex
	snapshots map[models.AgentRuntime]models.ModelSnapshot
}

func newMemSnapshots() *memSnapshots {
	return &memSnapshots{snapshots: map[models.AgentRuntime]models.ModelSnapshot{}}
}

func (m *memSnapshots) Find(_ context.Context, runtime models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot, found := m.snapshots[runtime]
	return snapshot, found, nil
}

func (m *memSnapshots) SaveSuccess(_ context.Context, runtime models.AgentRuntime, bin string, list []models.ModelRef, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.snapshots[runtime] = models.ModelSnapshot{Runtime: runtime, Models: list, Bin: bin, FetchedAt: at}
	return nil
}

func (m *memSnapshots) Delete(_ context.Context, runtime models.AgentRuntime) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.snapshots, runtime)
	return nil
}

func (m *memSnapshots) SaveFailure(_ context.Context, runtime models.AgentRuntime, message string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := m.snapshots[runtime]
	snapshot.Runtime = runtime
	snapshot.LastError = message
	snapshot.LastErrorAt = at
	m.snapshots[runtime] = snapshot
	return nil
}

// stubFetcher answers the listing of every runtime and records the runtimes it was asked for.
type stubFetcher struct {
	mu       sync.Mutex
	listing  models.ModelListing
	err      error
	requests []models.AgentRuntime
}

func (f *stubFetcher) Fetch(_ context.Context, runtime models.AgentRuntime) (models.ModelListing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, runtime)
	return f.listing, f.err
}

func (f *stubFetcher) asked() []models.AgentRuntime {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]models.AgentRuntime(nil), f.requests...)
}

var _ outbound.ModelFetchPort = (*stubFetcher)(nil)

// modelsHarness serves the bar over the snapshot catalog, the same one the app wires, so the answers depend on what
// the snapshots hold and what the refresh stored.
func modelsHarness(t *testing.T, runtime models.AgentRuntime, snapshots *memSnapshots, fetcher *stubFetcher) harness {
	t.Helper()
	repository := &fakeRepository{settings: models.AgentSettings{Runtime: runtimeRef(runtime)}}
	snapshotCatalog := catalog.NewSnapshotModelCatalog(snapshots, map[models.AgentRuntime]string{runtime: "pi"}, nil)
	profiles := &fakeProfiles{catalog: models.ProfileCatalog{Names: []string{"Claude"}}}
	listRuntimes := application.NewListRuntimes(allInstalled{})
	clock := func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) }
	handlers := inbound.NewHandlers(
		application.NewGetAgentSettings(repository),
		application.NewUpdateAgentSettings(repository, snapshotCatalog, profiles),
		application.NewListModels(repository, snapshotCatalog),
		application.NewListProfiles(profiles),
		listRuntimes,
	).WithModelCatalog(
		application.NewGetModelCatalogStatus(snapshots),
		application.NewRefreshModelCatalog(listRuntimes, fetcher, snapshots, repository, clock, nil),
	)
	router := chi.NewRouter()
	handlers.Mount(router)
	return harness{router: web.Locale(router), repository: repository, notifier: &countingNotifier{}}
}

// Until the first listing arrives the bar says so and polls itself, morphing the swap.
func TestBarShowsLoadingAndPollsUntilTheFirstListingArrives(t *testing.T) {
	h := modelsHarness(t, models.RuntimePi, newMemSnapshots(), &stubFetcher{})

	rec := h.get(t, "/agent-settings/bar")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	require.Contains(t, body, "Loading models")
	require.Contains(t, body, `hx-get="/agent-settings/bar"`)
	require.Contains(t, body, `hx-trigger="every 3s [!document.hidden]"`)
	require.Contains(t, body, `hx-swap="morph:outerHTML"`)
	require.NotContains(t, body, "error de catálogo", "pending is not an error")
}

// A failed refresh keeps the stored list selectable and shows the failure as a notice, not as the list's error.
func TestBarKeepsTheStoredListAndNoticesTheFailedRefresh(t *testing.T) {
	snapshots := newMemSnapshots()
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	require.NoError(t, snapshots.SaveSuccess(context.Background(), models.RuntimePi, "pi", []models.ModelRef{{Provider: "anthropic", Model: "claude-5"}}, at))
	require.NoError(t, snapshots.SaveFailure(context.Background(), models.RuntimePi, "tiempo de espera agotado listando modelos", at))
	h := modelsHarness(t, models.RuntimePi, snapshots, &stubFetcher{})

	body := h.get(t, "/agent-settings/bar").Body.String()

	require.Contains(t, body, "claude-5")
	require.Contains(t, body, "Last model refresh failed: tiempo de espera agotado listando modelos")
	require.NotContains(t, body, "Loading models")
	require.NotContains(t, body, "error de catálogo")
}

// A runtime that only ever failed shows the failure with a button that asks for the list again.
func TestBarShowsAStoredFailureWithARetryButton(t *testing.T) {
	snapshots := newMemSnapshots()
	require.NoError(t, snapshots.SaveFailure(context.Background(), models.RuntimePi, "tiempo de espera agotado", time.Now()))
	h := modelsHarness(t, models.RuntimePi, snapshots, &stubFetcher{})

	body := h.get(t, "/agent-settings/bar").Body.String()

	require.Contains(t, body, "error de catálogo: tiempo de espera agotado")
	require.Contains(t, body, `hx-post="/agent-settings/models/refresh"`)
	require.NotContains(t, body, "Loading models")
}

// The manual refresh lists the selected agent with the request context and answers the bar with the new list.
func TestRefreshModelsListsTheSelectedAgentAndAnswersTheBar(t *testing.T) {
	snapshots := newMemSnapshots()
	fetcher := &stubFetcher{listing: models.ModelListing{Bin: "pi", Models: []models.ModelRef{{Provider: "openai", Model: "gpt-5"}}}}
	h := modelsHarness(t, models.RuntimePi, snapshots, fetcher)

	rec := h.post(t, "/agent-settings/models/refresh", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []models.AgentRuntime{models.RuntimePi}, fetcher.asked())
	body := rec.Body.String()
	require.Contains(t, body, `id="agent-settings-bar"`)
	require.Contains(t, body, "gpt-5")
	require.NotContains(t, body, "Loading models")
}

// A refresh that fails keeps the answer of the bar honest: the failure, with the retry button.
func TestRefreshModelsShowsAFailedListingWithTheRetryButton(t *testing.T) {
	snapshots := newMemSnapshots()
	fetcher := &stubFetcher{err: errors.New("agente roto")}
	h := modelsHarness(t, models.RuntimePi, snapshots, fetcher)

	body := h.post(t, "/agent-settings/models/refresh", nil).Body.String()

	require.Contains(t, body, "error de catálogo: agente roto")
	require.Contains(t, body, `hx-post="/agent-settings/models/refresh"`)
}

// Without a chosen agent there is nothing to list: the refresh runs nothing and answers the bar.
func TestRefreshModelsWithoutAChosenAgentListsNothing(t *testing.T) {
	fetcher := &stubFetcher{}
	repository := &fakeRepository{}
	snapshotCatalog := catalog.NewSnapshotModelCatalog(newMemSnapshots(), map[models.AgentRuntime]string{}, nil)
	listRuntimes := application.NewListRuntimes(allInstalled{})
	handlers := inbound.NewHandlers(
		application.NewGetAgentSettings(repository),
		application.NewUpdateAgentSettings(repository, snapshotCatalog, &fakeProfiles{}),
		application.NewListModels(repository, snapshotCatalog),
		application.NewListProfiles(&fakeProfiles{}),
		listRuntimes,
	).WithModelCatalog(nil, application.NewRefreshModelCatalog(listRuntimes, fetcher, newMemSnapshots(), repository, time.Now, nil))
	router := chi.NewRouter()
	handlers.Mount(router)
	h := harness{router: web.Locale(router), repository: repository}

	rec := h.post(t, "/agent-settings/models/refresh", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, fetcher.asked())
	require.Contains(t, rec.Body.String(), `id="agent-settings-bar"`)
}
