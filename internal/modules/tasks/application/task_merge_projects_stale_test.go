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

// clearingStore wraps the projects store of a multi-project task. It fails the range clear of the workspaces it is
// given, and records every clear.
type clearingStore struct {
	*fakeTaskProjects
	failClear map[string]error
	clears    []string
}

var _ outbound.TaskProjectRepository = (*clearingStore)(nil)

// ClearRange records the call and fails for the workspaces set to fail.
func (c *clearingStore) ClearRange(ctx context.Context, id models.TaskID, workspaceID string) error {
	c.clears = append(c.clears, workspaceID)
	if err := c.failClear[workspaceID]; err != nil {
		return err
	}
	return c.fakeTaskProjects.ClearRange(ctx, id, workspaceID)
}

// repinning answers the pins of a repository with the ranges listed for it, in order. A repository without a list gets
// the default range of the fake, so a test sees which range a retry pins and stores.
type repinning struct {
	*mergeByRepo
	ranges map[string][]models.DiffRange
}

var _ outbound.Worktree = (*repinning)(nil)

// PinRange records the pin and answers with the next listed range of the repository.
func (r *repinning) PinRange(ctx context.Context, repo string, base string, branch string, pinRef string) (models.DiffRange, error) {
	queue := r.ranges[repo]
	if len(queue) == 0 {
		return r.mergeByRepo.PinRange(ctx, repo, base, branch, pinRef)
	}
	if _, err := r.mergeByRepo.PinRange(ctx, repo, base, branch, pinRef); err != nil {
		return models.DiffRange{}, err
	}
	r.ranges[repo] = queue[1:]
	return queue[0], nil
}

// A conflict in an extra repository means its merge did not happen, so the range stored for it before the merge is
// dropped before the task stops: a retry pins it again instead of reusing a range the branch may have outgrown.
func TestMergeMultiProjectConflictInExtraDropsItsRangeBeforeStopping(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &clearingStore{fakeTaskProjects: projects}
	worktrees.outcomes["/repos/web"] = models.ConflictOutcome([]string{"main.go"})

	outcome, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Equal(t, []string{"ws-web"}, store.clears)
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: "ws-api", BaseBranch: "develop", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}},
		{WorkspaceID: "ws-web"},
	}, projects.stored[task.ID.String()])
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: conflictos en "+folder("ws-web", "web")+": main.go. Integradas: "+folder(ownWorkspace, "demo")+", "+folder("ws-api", "api")+". Pendientes: ninguna", *repo.errorTexts[len(repo.errorTexts)-1])
	assert.Empty(t, worktrees.events)
}

// The retry after an extra conflict pins that repository again, stores the new range and merges it. The repository
// merged before the conflict is not merged again, and the diff of the project reads the new range.
func TestMergeMultiProjectRetryAfterExtraConflictPinsAgainAndKeepsTheNewRange(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &clearingStore{fakeTaskProjects: projects}
	pins := &repinning{mergeByRepo: worktrees, ranges: map[string][]models.DiffRange{
		"/repos/web": {{BaseSHA: "old-base", HeadSHA: "old-head"}, {BaseSHA: "new-base", HeadSHA: "new-head"}},
	}}
	worktrees.outcomes["/repos/web"] = models.ConflictOutcome([]string{"main.go"})
	merge := application.NewMergeTask(lifecycleWithStore(repo, store), pins, nil, nil)
	_, err := merge.Execute(context.Background(), task.ID)
	require.NoError(t, err)
	// The repository keeps the range that RecordDiffRange stored for the primary.
	current := repo.tasks[task.ID]
	current.DiffRange = &repo.diffRanges[0]
	repo.tasks[task.ID] = current

	delete(worktrees.outcomes, "/repos/web")
	worktrees.pinned = nil
	outcome, err := merge.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	require.Len(t, worktrees.pinned, 1, "only web is pinned again: the primary range was kept")
	assert.True(t, strings.HasPrefix(worktrees.pinned[0], "/repos/web|"))
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: "ws-api", BaseBranch: "develop", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}},
		{WorkspaceID: "ws-web", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "new-base", HeadSHA: "new-head"}},
	}, projects.stored[task.ID.String()])
	assert.Equal(t, 1, callsTo(worktrees.merged, "/repos/api"), "api was merged before the conflict and is not merged again")
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
	assert.Len(t, worktrees.containerRemoved, 1)

	_, err = application.NewGetTaskDiff(multiProjectLifecycle(repo, projects), worktrees.fakeWorktree).ExecuteFor(context.Background(), task.ID, "ws-web")
	require.NoError(t, err)
	assert.Equal(t, []models.DiffRange{{BaseSHA: "new-base", HeadSHA: "new-head"}}, worktrees.rangeCalls)
}

// A conflict in the primary repository drops its range the same way: the retry pins it again and records the new one.
func TestMergeMultiProjectConflictInPrimaryDropsItsRangeAndRepinsOnRetry(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &clearingStore{fakeTaskProjects: projects}
	pins := &repinning{mergeByRepo: worktrees, ranges: map[string][]models.DiffRange{
		"/repos/demo": {{BaseSHA: "old-base", HeadSHA: "old-head"}, {BaseSHA: "new-base", HeadSHA: "new-head"}},
	}}
	worktrees.outcomes["/repos/demo"] = models.ConflictOutcome([]string{"README.md"})
	merge := application.NewMergeTask(lifecycleWithStore(repo, store), pins, nil, nil)

	outcome, err := merge.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Equal(t, 1, repo.clearedRanges, "the primary range is dropped")
	assert.Empty(t, store.clears, "the extra repositories were not reached, so they have no range to drop")
	assert.Equal(t, "integración parcial: conflictos en "+folder(ownWorkspace, "demo")+": README.md. Integradas: ninguna. Pendientes: "+folder("ws-api", "api")+", "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])

	delete(worktrees.outcomes, "/repos/demo")
	outcome, err = merge.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, []models.DiffRange{{BaseSHA: "old-base", HeadSHA: "old-head"}, {BaseSHA: "new-base", HeadSHA: "new-head"}}, repo.diffRanges, "the retry pins the primary again and records the new range")
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
}

// A plain error of a merge does not say whether the merge happened, so the range stored for that repository is kept:
// nothing is dropped and the task stops with the error in its note.
func TestMergeMultiProjectPlainMergeErrorKeepsTheStoredRange(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &clearingStore{fakeTaskProjects: projects}
	worktrees.errs["/repos/api"] = errors.New("git se cayó")

	_, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "git se cayó")
	assert.Empty(t, store.clears)
	assert.Equal(t, 0, repo.clearedRanges)
	assert.Equal(t, &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}, projects.stored[task.ID.String()][0].DiffRange)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: error en "+folder("ws-api", "api")+": git se cayó. Integradas: "+folder(ownWorkspace, "demo")+". Pendientes: "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}

// When the range of the conflicting extra cannot be dropped, the cause joins the stop note. The merge still stops before
// the next repository: nothing after it is merged and nothing is removed.
func TestMergeMultiProjectExtraClearFailureIsAddedToTheStopNote(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	store := &clearingStore{fakeTaskProjects: projects, failClear: map[string]error{"ws-api": errors.New("disco lleno")}}
	worktrees.outcomes["/repos/api"] = models.ConflictOutcome([]string{"README.md"})

	outcome, err := application.NewMergeTask(lifecycleWithStore(repo, store), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Len(t, worktrees.merged, 2, "web is not merged")
	assert.Empty(t, worktrees.events)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: conflictos en "+folder("ws-api", "api")+": README.md; no se pudo borrar el rango guardado de "+folder("ws-api", "api")+": disco lleno. Integradas: "+folder(ownWorkspace, "demo")+". Pendientes: "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}

// When the range of the conflicting primary cannot be dropped, the cause joins the stop note and nothing else is merged.
func TestMergeMultiProjectPrimaryClearFailureIsAddedToTheStopNote(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	repo.clearRangeErr = errors.New("disco lleno")
	worktrees.outcomes["/repos/demo"] = models.ConflictOutcome([]string{"README.md"})

	outcome, err := application.NewMergeTask(lifecycleWithStore(repo, &clearingStore{fakeTaskProjects: projects}), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Len(t, worktrees.merged, 1, "the extra repositories are not merged")
	assert.Empty(t, worktrees.events)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: conflictos en "+folder(ownWorkspace, "demo")+": README.md; no se pudo borrar el rango guardado de "+folder(ownWorkspace, "demo")+": disco lleno. Integradas: ninguna. Pendientes: "+folder("ws-api", "api")+", "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}
