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

// rangeFailures wraps the projects store of a multi-project task. It fails the range write (RecordRange) or the merged
// mark (MarkMerged) of the workspaces it is given, and records every call. A failing mark fails once.
type rangeFailures struct {
	*fakeTaskProjects
	failRange map[string]error
	failMark  map[string]error
	// rangeCalls and markCalls list the workspaces of the calls; merges is read to know how many repositories were
	// merged when each range was written.
	rangeCalls    []string
	markCalls     []string
	merges        *mergeByRepo
	mergedAtRange []int
}

var _ outbound.TaskProjectRepository = (*rangeFailures)(nil)

// RecordRange records the call and stores the range unless the workspace is set to fail.
func (f *rangeFailures) RecordRange(ctx context.Context, id models.TaskID, workspaceID string, rng models.DiffRange) error {
	f.rangeCalls = append(f.rangeCalls, workspaceID)
	f.mergedAtRange = append(f.mergedAtRange, len(f.merges.merged))
	if err := f.failRange[workspaceID]; err != nil {
		return err
	}
	return f.fakeTaskProjects.RecordRange(ctx, id, workspaceID, rng)
}

// MarkMerged records the call and fails once for the workspaces set to fail.
func (f *rangeFailures) MarkMerged(ctx context.Context, id models.TaskID, workspaceID string, rng *models.DiffRange) error {
	f.markCalls = append(f.markCalls, workspaceID)
	if err := f.failMark[workspaceID]; err != nil {
		delete(f.failMark, workspaceID)
		return err
	}
	return f.fakeTaskProjects.MarkMerged(ctx, id, workspaceID, rng)
}

// lifecycleWithStore is multiProjectLifecycle with any project store, so a test can wrap the fake.
func lifecycleWithStore(repo *fakeRepository, store outbound.TaskProjectRepository) *application.TaskLifecycle {
	lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, relatedWorkspaces(), clock)
	lifecycle.SetTaskProjects(store)
	return lifecycle
}

// callsTo counts the merge calls made to one repository path.
func callsTo(calls []string, repoPath string) int {
	count := 0
	for _, call := range calls {
		if strings.HasPrefix(call, repoPath+"|") {
			count++
		}
	}
	return count
}

// A range that cannot be written before an extra repository is merged stops the merge there: that repository is not
// merged, the task waits in conflict with a note that names it and the cause, and nothing is removed.
func TestMergeMultiProjectRangeWriteFailureStopsBeforeTheExtraMerge(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &rangeFailures{fakeTaskProjects: projects, failRange: map[string]error{"ws-api": errors.New("disco lleno")}, merges: worktrees}

	_, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "disco lleno")
	assert.Equal(t, []string{"/repos/demo|" + task.BaseBranch + "|" + task.Branch + "|" + mergeMessage(task)}, worktrees.merged, "only the primary is merged: api and web are not touched")
	assert.Equal(t, 0, callsTo(worktrees.merged, "/repos/api"), "the extra repository is not merged")
	assert.Empty(t, worktrees.events)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: no se pudo guardar el rango de "+folder("ws-api", "api")+": disco lleno. Integradas: "+folder(ownWorkspace, "demo")+". Pendientes: "+folder("ws-api", "api")+", "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
	assert.False(t, projects.stored[task.ID.String()][0].Merged)
}

// The primary range must be recorded before the primary merge: when it cannot be written the primary is not merged,
// nothing is removed and the note names the primary repository and the cause.
func TestMergeMultiProjectPrimaryRangeWriteFailureStopsBeforeItsMerge(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	repo.recordRangeErr = errors.New("disco lleno")
	store := &rangeFailures{fakeTaskProjects: projects, merges: worktrees}

	_, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "disco lleno")
	assert.Empty(t, worktrees.merged, "the primary is not merged when its range is not recorded")
	assert.Empty(t, worktrees.events)
	assert.Empty(t, store.rangeCalls)
	assert.Empty(t, store.markCalls)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: no se pudo guardar el rango de "+folder(ownWorkspace, "demo")+": disco lleno. Integradas: ninguna. Pendientes: "+folder(ownWorkspace, "demo")+", "+folder("ws-api", "api")+", "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}

// When the merged mark fails after a clean merge, the task waits in conflict with the range already recorded. The retry
// does not pin the extra repository again and keeps its range; its merge is repeated, which git reports as a no-op.
func TestMergeMultiProjectMarkFailureDoesNotPinAgainOnRetry(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &rangeFailures{fakeTaskProjects: projects, failMark: map[string]error{"ws-api": errors.New("base de datos ocupada")}, merges: worktrees}
	merge := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil)

	_, err := merge.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "base de datos ocupada")
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: no se pudo guardar el estado de "+folder("ws-api", "api")+": base de datos ocupada. Integradas: "+folder(ownWorkspace, "demo")+", "+folder("ws-api", "api")+". Pendientes: "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
	assert.Empty(t, worktrees.events, "no worktree is removed while a repository is not marked")
	stored := projects.stored[task.ID.String()][0]
	assert.False(t, stored.Merged)
	assert.Equal(t, &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}, stored.DiffRange, "the range written before the merge is kept")

	// The retry runs after the primary range was stored, as the repository keeps it.
	current := repo.tasks[task.ID]
	current.DiffRange = &repo.diffRanges[0]
	repo.tasks[task.ID] = current
	worktrees.pinned = nil
	outcome, err := merge.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	require.Len(t, worktrees.pinned, 1, "api keeps its recorded range: only web is pinned")
	assert.True(t, strings.HasPrefix(worktrees.pinned[0], "/repos/web|"))
	assert.Equal(t, []string{"ws-api", "ws-web"}, store.rangeCalls, "the extra range is written once, before its first merge")
	assert.Equal(t, 2, callsTo(worktrees.merged, "/repos/api"), "api is merged again: git reports the no-op")
	stored = projects.stored[task.ID.String()][0]
	assert.True(t, stored.Merged)
	assert.Equal(t, &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}, stored.DiffRange, "the retry keeps the recorded range")
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
	assert.Len(t, worktrees.containerRemoved, 1)
}

// A clean multi-project merge writes one range per repository, before that repository is merged: the primary range
// is recorded once, and each extra range is written after the repositories before it and before its own merge.
func TestMergeMultiProjectRecordsOneRangePerRepoBeforeItsMerge(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &rangeFailures{fakeTaskProjects: projects, merges: worktrees}

	outcome, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Len(t, repo.diffRanges, 1, "the primary range is recorded once")
	assert.Equal(t, []string{"ws-api", "ws-web"}, store.rangeCalls, "each extra range is written once")
	assert.Equal(t, []int{1, 2}, store.mergedAtRange, "api's range is written with only the primary merged, web's with the primary and api merged")
	assert.Equal(t, []string{"ws-api", "ws-web"}, store.markCalls)
	assert.Len(t, worktrees.pinned, 3)
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
	assert.Len(t, worktrees.containerRemoved, 1)
}
