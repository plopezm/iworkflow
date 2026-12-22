package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// listedWorkspaces lists the given workspaces; the other lookups are the ones of every fixture.
type listedWorkspaces struct {
	fakeWorkspaces
	list []models.WorkspaceRef
}

func (w listedWorkspaces) List(context.Context) ([]models.WorkspaceRef, error) {
	return w.list, nil
}

// staleFixture is a remote task of this node whose result ref the demo repository still holds, with two workspaces to sweep.
type staleFixture struct {
	task    models.Task
	repo    *fakeRepository
	results *fakeNodeResults
	sweep   *application.NodeResultSync
	ref     string
}

func newStaleFixture(t *testing.T, status models.TaskStatus) *staleFixture {
	t.Helper()
	task := remoteTask(status)
	repo := newFakeRepository(task)
	lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, listedWorkspaces{list: []models.WorkspaceRef{
		{ID: "ws-1", Name: "demo", Path: "/repos/demo", BaseBranch: "main"},
		{ID: "ws-2", Name: "api", Path: "/repos/api", BaseBranch: "main"},
	}}, clock)
	ref, err := outbound.NodeResultRef(syncNode, task.ID.String())
	require.NoError(t, err)
	results := &fakeNodeResults{listed: map[string][]string{"/repos/demo": {ref}}}
	sweep := application.NewNodeResultSync(lifecycle, &fakeNodeWorktree{}, results, newFakeResultState(), clock)
	return &staleFixture{task: task, repo: repo, results: results, sweep: sweep, ref: ref}
}

// A merged task whose release failed after its merge left its copy behind: the sweep releases it, once.
func TestReleaseStaleReleasesTheResultOfAMergedTaskWhoseReleaseFailed(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)

	released, err := f.sweep.ReleaseStale(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, released)
	assert.Equal(t, []string{"/repos/demo|" + f.ref}, f.results.released)
}

// A discarded task leaves no copy behind either.
func TestReleaseStaleReleasesTheResultOfADiscardedTask(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusDiscarded)

	released, err := f.sweep.ReleaseStale(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, released)
	assert.Equal(t, []string{"/repos/demo|" + f.ref}, f.results.released)
}

// The copy of a task that is still open is kept: its review or its retry may still need it.
func TestReleaseStaleKeepsTheResultOfAnOpenTask(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusAwaitingReview)

	released, err := f.sweep.ReleaseStale(context.Background())

	require.NoError(t, err)
	assert.Zero(t, released)
	assert.Empty(t, f.results.released)
}

// The copy of a task that no longer exists is released: nothing can ask for it any more.
func TestReleaseStaleReleasesTheResultOfADeletedTask(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	delete(f.repo.tasks, f.task.ID)

	released, err := f.sweep.ReleaseStale(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, released)
}

// Only the result refs of this sweep's own namespace are deleted: another branch, a malformed name, and a ref whose node
// is not the node of the task are left alone.
func TestReleaseStaleLeavesRefsItDoesNotOwnAlone(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	f.results.listed["/repos/demo"] = []string{
		"refs/heads/main",
		"refs/relay/" + syncNode,
		"refs/relay/" + syncNode + "/not-a-task",
		"refs/relay/other-node/" + f.task.ID.String(),
	}

	released, err := f.sweep.ReleaseStale(context.Background())

	require.NoError(t, err)
	assert.Zero(t, released)
	assert.Empty(t, f.results.released)
}

// A repository that cannot be listed does not stop the sweep of the others, and its failure is returned.
func TestReleaseStaleGoesOnPastAListingFailure(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	f.results.listErrs = map[string]error{"/repos/demo": errors.New("listing failed")}
	f.results.listed["/repos/api"] = []string{f.ref}

	released, err := f.sweep.ReleaseStale(context.Background())

	require.ErrorContains(t, err, "listing failed")
	assert.Equal(t, 1, released)
	assert.Equal(t, []string{"/repos/api|" + f.ref}, f.results.released)
}

// The sync loop runs the sweep on every pass, so a release that failed earlier is retried without anything else.
func TestNodeResultSyncExecuteRetriesStaleReleases(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)

	synced, err := f.sweep.Execute(context.Background())

	require.NoError(t, err)
	assert.Zero(t, synced, "no node result is pending")
	assert.Equal(t, []string{"/repos/demo|" + f.ref}, f.results.released)
}

// lookupStore is a task store whose lookups fail for the tasks it is told to fail, and answer the rest from the fake. It counts
// every lookup.
type lookupStore struct {
	*fakeRepository
	failing map[models.TaskID]bool
	failAll bool
	lookups int
}

func (s *lookupStore) Find(ctx context.Context, id models.TaskID) (*models.Task, error) {
	s.lookups++
	if s.failAll || s.failing[id] {
		return nil, errors.New("database is locked")
	}
	return s.fakeRepository.Find(ctx, id)
}

// sweepWith is the sweep of the fixture over another task store.
func (f *staleFixture) sweepWith(store outbound.TaskRepository) *application.NodeResultSync {
	lifecycle := application.NewTaskLifecycle(store, &fakePublisher{}, listedWorkspaces{list: []models.WorkspaceRef{
		{ID: "ws-1", Name: "demo", Path: "/repos/demo", BaseBranch: "main"},
		{ID: "ws-2", Name: "api", Path: "/repos/api", BaseBranch: "main"},
	}}, clock)
	return application.NewNodeResultSync(lifecycle, &fakeNodeWorktree{}, f.results, newFakeResultState(), clock)
}

// mergedCopy adds a merged task of this node to the store and returns its result ref.
func (f *staleFixture) mergedCopy(t *testing.T) string {
	t.Helper()
	task := remoteTask(models.StatusMerged)
	f.repo.tasks[task.ID] = task
	ref, err := outbound.NodeResultRef(syncNode, task.ID.String())
	require.NoError(t, err)
	return ref
}

// A row whose lookup fails is skipped: the copies of the other tasks are still released, and the failure is returned.
func TestReleaseStaleSkipsARowWhoseLookupFailsAndReleasesTheRest(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	okRef := f.mergedCopy(t)
	f.results.listed["/repos/demo"] = []string{f.ref, okRef}
	store := &lookupStore{fakeRepository: f.repo, failing: map[models.TaskID]bool{f.task.ID: true}}

	released, err := f.sweepWith(store).ReleaseStale(context.Background())

	require.ErrorContains(t, err, "database is locked")
	assert.Equal(t, 2, store.lookups, "the failing row is looked up, and so is the copy after it")
	assert.Equal(t, 1, released)
	assert.Equal(t, []string{"/repos/demo|" + okRef}, f.results.released, "the later copy is released; the failing row is kept for the next pass")
}

// A store that fails every lookup is a store-wide outage: the sweep stops after three failed lookups in a row, so it does not ask
// the store once per copy. The three failures are returned, joined, and the next pass retries.
func TestReleaseStaleStopsAfterThreeConsecutiveFailedLookups(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	refs := []string{f.ref}
	for range 4 {
		refs = append(refs, newStaleRefFor(t, newTaskIDValue(t)))
	}
	f.results.listed["/repos/demo"] = refs
	store := &lookupStore{fakeRepository: f.repo, failAll: true}

	released, err := f.sweepWith(store).ReleaseStale(context.Background())

	require.ErrorContains(t, err, "database is locked")
	assert.Equal(t, 3, strings.Count(err.Error(), "database is locked"), "one error per failed lookup before the stop")
	assert.Equal(t, 3, store.lookups, "the sweep stops at the third consecutive failure")
	assert.Zero(t, released)
	assert.Empty(t, f.results.released)
}

// Only consecutive failures stop the sweep: a successful lookup resets the count, so failures spread over the pass do not.
func TestReleaseStaleFailuresSpreadOverThePassDoNotStopIt(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	failing := map[models.TaskID]bool{}
	var refs []string
	for i := range 6 {
		var ref string
		if i%3 == 2 {
			ref = f.mergedCopy(t)
		} else {
			id := newTaskIDValue(t)
			failing[id] = true
			ref = newStaleRefFor(t, id)
		}
		refs = append(refs, ref)
	}
	f.results.listed["/repos/demo"] = refs
	store := &lookupStore{fakeRepository: f.repo, failing: failing}

	released, err := f.sweepWith(store).ReleaseStale(context.Background())

	require.ErrorContains(t, err, "database is locked")
	assert.Equal(t, 6, store.lookups, "no run of three failures in a row, so every copy is looked up")
	assert.Equal(t, 2, released)
}

// newStaleRefFor is the result ref of a task of this node.
func newStaleRefFor(t *testing.T, id models.TaskID) string {
	t.Helper()
	ref, err := outbound.NodeResultRef(syncNode, id.String())
	require.NoError(t, err)
	return ref
}

// The copy of a task of this node that is not closed is kept whatever its status: only a merged or discarded task, or one that
// no longer exists, releases it. A running task, a failed one and a conflicted one still need their copy.
func TestReleaseStaleKeepsTheResultOfANotClosedTaskOfThisNode(t *testing.T) {
	t.Parallel()
	for _, status := range []models.TaskStatus{models.StatusStarting, models.StatusRunning, models.StatusFailed, models.StatusConflict} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			f := newStaleFixture(t, status)

			released, err := f.sweep.ReleaseStale(context.Background())

			require.NoError(t, err)
			assert.Zero(t, released)
			assert.Empty(t, f.results.released)
		})
	}
}
