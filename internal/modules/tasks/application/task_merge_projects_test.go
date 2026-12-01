package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// mergeByRepo is the git port of the container merges: each repository answers its own merge, with the outcome or
// the error given for its path. Every merge is recorded in fakeWorktree.merged, as the other fakes do.
type mergeByRepo struct {
	*fakeWorktree
	outcomes map[string]models.MergeOutcome
	errs     map[string]error
}

var _ outbound.Worktree = (*mergeByRepo)(nil)

// Merge records the call and answers for its repository.
func (m *mergeByRepo) Merge(_ context.Context, repo string, base string, branch string, message string) (models.MergeOutcome, error) {
	m.merged = append(m.merged, repo+"|"+base+"|"+branch+"|"+message)
	if err := m.errs[repo]; err != nil {
		return models.MergeOutcome{}, err
	}
	if outcome, ok := m.outcomes[repo]; ok {
		return outcome, nil
	}
	return models.MergedOutcome(), nil
}

// containerMergeFixture is a task of three repositories: the primary "demo" (ws-1, base main), then "api" (base
// develop) and "web" (no base, so the base of its workspace: main).
func containerMergeFixture(t *testing.T) (models.Task, *fakeRepository, *fakeTaskProjects, *mergeByRepo) {
	t.Helper()
	task := newTask(models.StatusAwaitingReview)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "develop"}, {WorkspaceID: "ws-web"}}
	worktrees := &mergeByRepo{fakeWorktree: &fakeWorktree{}, outcomes: map[string]models.MergeOutcome{}, errs: map[string]error{}}
	return task, newFakeRepository(task), projects, worktrees
}

// folder is the name of the folder of a repository inside the container, which is the label the notes use.
func folder(workspaceID string, name string) string {
	return models.WorkspaceDirName(name, workspaceID)
}

// mergeMessage is the commit message of the merge of a task, as the single-project merge writes it.
func mergeMessage(task models.Task) string {
	return "Merge tarea pi: " + task.Title
}

// Every repository is merged in order, each one pinned before its merge; the primary range is recorded, the extra ones
// are marked with their range, and only then the worktrees and the container are removed, once.
func TestMergeMultiProjectTaskMergesEveryRepoThenCleansUpOnce(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)

	outcome, err := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, []string{
		"/repos/demo|" + task.BaseBranch + "|" + task.Branch + "|" + mergeMessage(task),
		"/repos/api|develop|" + task.Branch + "|" + mergeMessage(task),
		"/repos/web|main|" + task.Branch + "|" + mergeMessage(task),
	}, worktrees.merged)
	assert.Len(t, worktrees.pinned, 3)
	assert.Equal(t, []models.DiffRange{{BaseSHA: "base-sha", HeadSHA: "head-sha"}}, repo.diffRanges)
	assert.Equal(t, []models.TaskProject{
		{WorkspaceID: "ws-api", BaseBranch: "develop", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}},
		{WorkspaceID: "ws-web", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}},
	}, projects.stored[task.ID.String()])
	assert.Equal(t, []string{
		"remove|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace),
		"remove|" + containerRepoPath(task.WorktreePath, "api", "ws-api"),
		"remove|" + containerRepoPath(task.WorktreePath, "web", "ws-web"),
		"container|" + task.WorktreePath,
	}, worktrees.events)
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
}

// A conflict in the second repository stops the merge: the note lists what merged, what conflicted and what is
// pending, and nothing is removed.
func TestMergeMultiProjectConflictInSecondRepoStopsWithANote(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	worktrees.outcomes["/repos/api"] = models.ConflictOutcome([]string{"README.md"})

	outcome, err := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Equal(t, []string{"README.md"}, outcome.Files)
	assert.Len(t, worktrees.merged, 2, "the repository after the conflict is not touched")
	assert.Empty(t, worktrees.events)
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: conflictos en "+folder("ws-api", "api")+": README.md. Integradas: "+folder(ownWorkspace, "demo")+". Pendientes: "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
	assert.Equal(t, []models.DiffRange{{BaseSHA: "base-sha", HeadSHA: "head-sha"}}, repo.diffRanges)
	assert.False(t, projects.stored[task.ID.String()][0].Merged)
}

// Retrying after the conflict is resolved does not merge the extra repositories already merged again: the merged
// one keeps its range, the primary keeps the range recorded before, and the pending one is merged.
func TestMergeMultiProjectRetryAfterConflictSkipsTheMergedExtras(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	worktrees.outcomes["/repos/web"] = models.ConflictOutcome([]string{"main.go"})
	merge := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, nil)
	_, err := merge.Execute(context.Background(), task.ID)
	require.NoError(t, err)
	// The repository keeps the range that RecordDiffRange stored for the primary.
	stored := repo.tasks[task.ID]
	stored.DiffRange = &repo.diffRanges[0]
	repo.tasks[task.ID] = stored

	delete(worktrees.outcomes, "/repos/web")
	worktrees.pinned = nil
	outcome, err := merge.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	require.Len(t, worktrees.pinned, 1, "the range of the conflicting repository was cleared, so only it is pinned again")
	assert.True(t, strings.HasPrefix(worktrees.pinned[0], "/repos/web|"))
	apiMerges := 0
	for _, call := range worktrees.merged {
		if strings.HasPrefix(call, "/repos/api|") {
			apiMerges++
		}
	}
	assert.Equal(t, 1, apiMerges, "the extra repository merged before the conflict is not merged again")
	assert.Equal(t, []models.DiffRange{{BaseSHA: "base-sha", HeadSHA: "head-sha"}}, repo.diffRanges, "the primary range is recorded once")
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
	assert.Len(t, worktrees.containerRemoved, 1)
}

// An error in the primary repository stops everything: no other repository is merged or marked, nothing is removed,
// and the task is left in conflict with a note.
func TestMergeMultiProjectErrorInPrimaryTouchesNothingElse(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	worktrees.errs["/repos/demo"] = werrors.MergeBlocked("sucio")

	_, err := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, nil).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.MergeBlocked(""))
	assert.Len(t, worktrees.merged, 1)
	assert.Equal(t, []string{"/repos/demo|" + task.BaseBranch + "|" + task.Branch + "|" + mergeMessage(task)}, worktrees.merged)
	assert.Len(t, repo.diffRanges, 1, "the primary range is stored before its merge, so a retry never re-pins it")
	assert.Empty(t, worktrees.events)
	for _, project := range projects.stored[task.ID.String()] {
		assert.False(t, project.Merged)
	}
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: error en "+folder(ownWorkspace, "demo")+": "+werrors.MergeBlocked("sucio").Error()+". Integradas: ninguna. Pendientes: "+folder("ws-api", "api")+", "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}

// A merged multi-project task shows the diff of each repository from the range recorded for it.
func TestGetTaskDiffOfAMergedMultiProjectTaskUsesTheRangeOfTheProject(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusMerged)
	task.DiffRange = &models.DiffRange{BaseSHA: "p-base", HeadSHA: "p-head"}
	repo := newFakeRepository(task)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{
		{WorkspaceID: "ws-api", BaseBranch: "develop", Merged: true, DiffRange: &models.DiffRange{BaseSHA: "a-base", HeadSHA: "a-head"}},
	}
	worktrees := &fakeWorktree{}
	diff := application.NewGetTaskDiff(multiProjectLifecycle(repo, projects), worktrees)

	_, err := diff.ExecuteFor(context.Background(), task.ID, "ws-api")
	require.NoError(t, err)
	_, err = diff.ExecuteFor(context.Background(), task.ID, "")
	require.NoError(t, err)
	_, err = diff.ExecuteFor(context.Background(), task.ID, "ws-web")

	require.ErrorIs(t, err, werrors.InvalidTaskProject("ws-web"))
	assert.Equal(t, []models.DiffRange{{BaseSHA: "a-base", HeadSHA: "a-head"}, {BaseSHA: "p-base", HeadSHA: "p-head"}}, worktrees.rangeCalls)
}

// remoteByWorkspace is the provider of the container merges: each workspace answers its own merge request, with the
// outcome or the error given for it (no entry means no open request). Every call is recorded as "<task>/<workspace>".
type remoteByWorkspace struct {
	outcomes map[string]outbound.RemoteMergeOutcome
	errs     map[string]error
	asked    []string
}

var _ outbound.RemoteMerge = (*remoteByWorkspace)(nil)

func (r *remoteByWorkspace) MergeOpenRequestFor(_ context.Context, taskID string, workspaceID string) (outbound.RemoteMergeOutcome, error) {
	r.asked = append(r.asked, taskID+"/"+workspaceID)
	if err := r.errs[workspaceID]; err != nil {
		return 0, err
	}
	if outcome, ok := r.outcomes[workspaceID]; ok {
		return outcome, nil
	}
	return outbound.RemoteNoOpenRequest, nil
}

func (r *remoteByWorkspace) PreviewMergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (outbound.RemoteMergeOutcome, error) {
	return r.MergeOpenRequestFor(ctx, taskID, workspaceID)
}

func (r *remoteByWorkspace) MergeOpenRequest(ctx context.Context, taskID string) (outbound.RemoteMergeOutcome, error) {
	return r.MergeOpenRequestFor(ctx, taskID, "")
}

func (r *remoteByWorkspace) PreviewMergeOpenRequest(ctx context.Context, taskID string) (outbound.RemoteMergeOutcome, error) {
	return r.MergeOpenRequestFor(ctx, taskID, "")
}

// Each repository asks the provider for its own request before its local merge: one merged on the provider (or already
// carrying the branch) is not merged locally, the others are, and the task still ends merged and cleaned up once.
func TestMergeMultiProjectMergesTheRequestOfEachRepositoryOnTheProvider(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	remote := &remoteByWorkspace{outcomes: map[string]outbound.RemoteMergeOutcome{ownWorkspace: outbound.RemoteAlreadyMerged, "ws-api": outbound.RemoteMerged}}

	outcome, err := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, remote).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	id := task.ID.String()
	assert.Equal(t, []string{id + "/" + ownWorkspace, id + "/ws-api", id + "/ws-web"}, remote.asked)
	assert.Equal(t, []string{"/repos/web|main|" + task.Branch + "|" + mergeMessage(task)}, worktrees.merged, "only the repository without a request on the provider is merged locally")
	assert.True(t, projects.stored[id][0].Merged)
	assert.Equal(t, &models.DiffRange{BaseSHA: "base-sha", HeadSHA: "head-sha"}, projects.stored[id][0].DiffRange, "a repository merged on the provider keeps its range")
	assert.True(t, projects.stored[id][1].Merged)
	assert.Len(t, worktrees.containerRemoved, 1)
	assert.Equal(t, models.StatusMerged, repo.tasks[task.ID].Status)
}

// A provider failure in an extra repository stops there like any other failure: the repositories before it stay
// integrated, the ones after it are not touched, nothing is removed and the note names the repository.
func TestMergeMultiProjectProviderFailureStopsAtThatRepository(t *testing.T) {
	t.Parallel()
	task, repo, projects, worktrees := containerMergeFixture(t)
	boom := werrors.MergeBlocked("proveedor caído")
	remote := &remoteByWorkspace{errs: map[string]error{"ws-api": boom}}

	_, err := application.NewMergeTask(multiProjectLifecycle(repo, projects), worktrees, nil, remote).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.MergeBlocked(""))
	assert.Equal(t, []string{"/repos/demo|" + task.BaseBranch + "|" + task.Branch + "|" + mergeMessage(task)}, worktrees.merged)
	assert.Len(t, remote.asked, 2, "the repository after the failure is not asked")
	assert.Empty(t, worktrees.events)
	for _, project := range projects.stored[task.ID.String()] {
		assert.False(t, project.Merged)
	}
	assert.Equal(t, models.StatusConflict, repo.tasks[task.ID].Status)
	assert.Equal(t, "integración parcial: error en la solicitud de integración de "+folder("ws-api", "api")+": "+boom.Error()+". Integradas: "+folder(ownWorkspace, "demo")+". Pendientes: "+folder("ws-web", "web"), *repo.errorTexts[len(repo.errorTexts)-1])
}
