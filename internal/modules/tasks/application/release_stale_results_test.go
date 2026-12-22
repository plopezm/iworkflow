package application_test

import (
	"context"
	"errors"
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

// failingFinds is a task store whose lookups all fail, the way a store that went down does. It counts the lookups.
type failingFinds struct {
	*fakeRepository
	lookups int
}

func (f *failingFinds) Find(context.Context, models.TaskID) (*models.Task, error) {
	f.lookups++
	return nil, errors.New("database is locked")
}

// A store that fails every lookup stops the sweep at its first failure: the copies it did not reach stay where they are, and
// the pass does not ask the store once per copy. The next pass retries them.
func TestReleaseStaleStopsAtAFailingLookupAndDoesNotAskPerCopy(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t, models.StatusMerged)
	other := newTaskIDValue(t)
	otherRef, err := outbound.NodeResultRef(syncNode, other.String())
	require.NoError(t, err)
	f.results.listed["/repos/demo"] = []string{f.ref, otherRef}
	store := &failingFinds{fakeRepository: f.repo}
	lifecycle := application.NewTaskLifecycle(store, &fakePublisher{}, listedWorkspaces{list: []models.WorkspaceRef{
		{ID: "ws-1", Name: "demo", Path: "/repos/demo", BaseBranch: "main"},
		{ID: "ws-2", Name: "api", Path: "/repos/api", BaseBranch: "main"},
	}}, clock)
	sweep := application.NewNodeResultSync(lifecycle, &fakeNodeWorktree{}, f.results, newFakeResultState(), clock)

	released, err := sweep.ReleaseStale(context.Background())

	require.ErrorContains(t, err, "database is locked")
	assert.Zero(t, released)
	assert.Equal(t, 1, store.lookups, "one failing lookup ends the pass; the copies behind it are not asked for one by one")
	assert.Empty(t, f.results.released)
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
