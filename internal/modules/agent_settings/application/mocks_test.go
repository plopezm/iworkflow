package application_test

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"iworkflow/internal/modules/agent_settings/domain/models"
)

// fakeRepository is an in-memory AgentSettingsRepositoryPort that records what was saved.
type fakeRepository struct {
	settings models.AgentSettings
	getErr   error
	saveErr  error
	saved    []models.AgentSettings
}

func (f *fakeRepository) Get(_ context.Context) (models.AgentSettings, error) {
	return f.settings, f.getErr
}

func (f *fakeRepository) Save(_ context.Context, settings models.AgentSettings) error {
	f.saved = append(f.saved, settings)
	return f.saveErr
}

// fakeModelCatalog returns a fixed list and records the runtimes it was asked for.
type fakeModelCatalog struct {
	models   []models.ModelRef
	err      error
	requests []models.AgentRuntime
}

func (f *fakeModelCatalog) List(_ context.Context, runtime models.AgentRuntime) ([]models.ModelRef, error) {
	f.requests = append(f.requests, runtime)
	return f.models, f.err
}

// fakeProfileCatalog returns a fixed catalog and counts the lookups.
type fakeProfileCatalog struct {
	catalog models.ProfileCatalog
	err     error
	calls   int
}

func (f *fakeProfileCatalog) List(_ context.Context) (models.ProfileCatalog, error) {
	f.calls++
	return f.catalog, f.err
}

// pinCall is one invocation of the profile pin port.
type pinCall struct {
	repoDir string
	profile *models.ProfileName
}

// fakePin records every pin applied.
type fakePin struct {
	calls []pinCall
	err   error
}

func (f *fakePin) Apply(_ context.Context, repoDir string, profile *models.ProfileName) error {
	f.calls = append(f.calls, pinCall{repoDir: filepath.Clean(repoDir), profile: profile})
	return f.err
}

// fakeAvailability reports as installed only the runtimes it holds; missing and undetermined are the answers it gives
// for the runtimes it holds in those sets.
type fakeAvailability struct {
	installed    map[models.AgentRuntime]bool
	missing      map[models.AgentRuntime]bool
	undetermined map[models.AgentRuntime]bool
}

func (f *fakeAvailability) Installed(_ context.Context, runtime models.AgentRuntime) bool {
	return f.installed[runtime]
}

func (f *fakeAvailability) Missing(_ context.Context, runtime models.AgentRuntime) bool {
	return f.missing[runtime]
}

func (f *fakeAvailability) Undetermined(_ context.Context, runtime models.AgentRuntime) bool {
	return f.undetermined[runtime]
}

// fakeFetcher answers a fresh listing per runtime and records the runtimes it was asked for (in any order: the
// refresh runs the runtimes concurrently).
type fakeFetcher struct {
	mu       sync.Mutex
	listings map[models.AgentRuntime]models.ModelListing
	errs     map[models.AgentRuntime]error
	requests []models.AgentRuntime
}

func (f *fakeFetcher) Fetch(_ context.Context, runtime models.AgentRuntime) (models.ModelListing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, runtime)
	if err := f.errs[runtime]; err != nil {
		return models.ModelListing{}, err
	}
	return f.listings[runtime], nil
}

// fakeSnapshots is an in-memory ModelSnapshotRepositoryPort.
type fakeSnapshots struct {
	mu        sync.Mutex
	snapshots map[models.AgentRuntime]models.ModelSnapshot
	saveErr   error
	failErr   error
	deleteErr error
	// deleted records the runtimes whose snapshot was deleted, in order.
	deleted []models.AgentRuntime
}

func (f *fakeSnapshots) Delete(_ context.Context, runtime models.AgentRuntime) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.snapshots, runtime)
	f.deleted = append(f.deleted, runtime)
	return nil
}

func newFakeSnapshots() *fakeSnapshots {
	return &fakeSnapshots{snapshots: map[models.AgentRuntime]models.ModelSnapshot{}}
}

func (f *fakeSnapshots) Find(_ context.Context, runtime models.AgentRuntime) (models.ModelSnapshot, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snapshot, found := f.snapshots[runtime]
	return snapshot, found, nil
}

func (f *fakeSnapshots) SaveSuccess(_ context.Context, runtime models.AgentRuntime, bin string, list []models.ModelRef, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.snapshots[runtime] = models.ModelSnapshot{Runtime: runtime, Models: list, Bin: bin, FetchedAt: at}
	return nil
}

func (f *fakeSnapshots) SaveFailure(_ context.Context, runtime models.AgentRuntime, message string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return f.failErr
	}
	snapshot := f.snapshots[runtime]
	snapshot.Runtime = runtime
	snapshot.LastError = message
	snapshot.LastErrorAt = at
	f.snapshots[runtime] = snapshot
	return nil
}
