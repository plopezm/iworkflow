package application_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// errWorkspaceStoreDown is a workspace lookup failure that is not "workspace not found".
var errWorkspaceStoreDown = errors.New("workspace store unavailable")

// ctxRecordingWorktrees is the git port of the rollback tests. It records each removal with the error of the context it
// ran with (nil when that context was not cancelled). Create fails for the repositories named in createErrByRepo.
type ctxRecordingWorktrees struct {
	outbound.Worktree
	createErrByRepo map[string]error
	created         []worktreeCreate
	removed         []ctxRecord
	containers      []ctxRecord
}

// ctxRecord is one removal: its path, its branch (empty for a container) and the error of its context.
type ctxRecord struct {
	path   string
	branch string
	ctxErr error
}

// WorktreePath places the worktree under "/wt", the way the start fixtures expect.
func (w *ctxRecordingWorktrees) WorktreePath(workspaceName string, dirName string) string {
	return "/wt/" + workspaceName + "/" + dirName
}

func (w *ctxRecordingWorktrees) BranchExists(context.Context, string, string) (bool, error) {
	return true, nil
}

func (w *ctxRecordingWorktrees) Create(_ context.Context, repo string, base string, branch string, path string) error {
	w.created = append(w.created, worktreeCreate{repo: repo, base: base, branch: branch, path: path})
	return w.createErrByRepo[repo]
}

func (w *ctxRecordingWorktrees) Remove(ctx context.Context, _ string, path string, branch string) error {
	w.removed = append(w.removed, ctxRecord{path: path, branch: branch, ctxErr: ctx.Err()})
	return nil
}

func (w *ctxRecordingWorktrees) RemoveContainer(ctx context.Context, path string) error {
	w.containers = append(w.containers, ctxRecord{path: path, ctxErr: ctx.Err()})
	return nil
}

// A cancelled request does not stop the rollback of a failed multi-project start: the repository created first is removed
// with its branch and then the container, and both removals run on a context that is not cancelled.
func TestStartTaskRollbackRemovesEverythingWhenTheRequestIsCancelled(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "develop"}}
	fx.lifecycle = multiProjectLifecycle(fx.repo, projects)
	worktrees := &ctxRecordingWorktrees{createErrByRepo: map[string]error{"/repos/api": werrors.Git("no space left")}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := startWithGitPort(fx, worktrees, newUUID).Execute(ctx, task.ID)

	require.ErrorIs(t, err, werrors.Git("no space left"))
	require.ErrorIs(t, ctx.Err(), context.Canceled, "the request context is cancelled for the whole start")
	require.Len(t, worktrees.created, 2, "the failing repository was attempted after the first one was created")
	branch := worktrees.created[0].branch
	container := filepath.Dir(worktrees.created[0].path)
	assert.Equal(t, []ctxRecord{{path: containerRepoPath(container, "demo", ownWorkspace), branch: branch, ctxErr: nil}}, worktrees.removed)
	assert.Equal(t, []ctxRecord{{path: container, ctxErr: nil}}, worktrees.containers)
}

// startWithGitPort builds the start use case over the fixture's ports, with the given git port.
func startWithGitPort(fx *startFixture, worktrees outbound.Worktree, generate application.UUIDGenerator) *application.StartTask {
	related := application.NewPrepareRelatedLaunch(application.NewListTaskRelatedProjects(fx.related, relatedWorkspaces()), fx.probe)
	return application.NewStartTask(fx.lifecycle, worktrees, fx.runtime, fx.settings, &resumeSink{}, fx.attachments, fx.storage, related, generate, clock)
}

// lookupWithFailures answers the workspace lookups of relatedWorkspaces(), except the workspaces named in failures.
type lookupWithFailures struct {
	knownWorkspaces
	failures map[string]error
}

func (l lookupWithFailures) Find(ctx context.Context, workspaceID string) (*models.WorkspaceRef, error) {
	if err, failed := l.failures[workspaceID]; failed {
		return nil, err
	}
	return l.knownWorkspaces.Find(ctx, workspaceID)
}

// removalLifecycle builds the lifecycle of a multi-project task whose workspace lookups fail as given.
func removalLifecycle(repo *fakeRepository, projects *fakeTaskProjects, failures map[string]error) *application.TaskLifecycle {
	lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, lookupWithFailures{knownWorkspaces: relatedWorkspaces(), failures: failures}, clock)
	lifecycle.SetTaskProjects(projects)
	return lifecycle
}

// removalUseCases are the use cases that remove the worktrees of a task.
var removalUseCases = []struct {
	name string
	run  func(lifecycle *application.TaskLifecycle, worktrees *fakeWorktree, id models.TaskID) error
}{
	{name: "discard", run: func(lifecycle *application.TaskLifecycle, worktrees *fakeWorktree, id models.TaskID) error {
		return application.NewDiscardTask(lifecycle, worktrees, &fakeRuntime{}).Execute(context.Background(), id)
	}},
	{name: "reset", run: func(lifecycle *application.TaskLifecycle, worktrees *fakeWorktree, id models.TaskID) error {
		return application.NewResetTask(lifecycle, worktrees, &fakeRuntime{}).Execute(context.Background(), id)
	}},
}

// An extra project whose workspace no longer exists does not block the removal: its repository is skipped, and the
// other repositories and the container are still removed.
func TestRemovalSkipsAnExtraProjectWhoseWorkspaceIsGone(t *testing.T) {
	t.Parallel()
	for _, useCase := range removalUseCases {
		t.Run(useCase.name, func(t *testing.T) {
			t.Parallel()
			task, repo, projects := multiProjectTask(t, models.StatusAwaitingReview)
			worktrees := &fakeWorktree{}
			lifecycle := removalLifecycle(repo, projects, map[string]error{"ws-api": werrors.WorkspaceNotFound("ws-api")})

			err := useCase.run(lifecycle, worktrees, task.ID)

			require.NoError(t, err)
			assert.Equal(t, []string{
				"/repos/demo|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + task.Branch,
			}, worktrees.removed, "only the repository of the primary workspace is removed")
			assert.Equal(t, []string{
				"remove|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace),
				"container|" + task.WorktreePath,
			}, worktrees.events)
		})
	}
}

// A failed lookup of the primary workspace, or any lookup error other than "workspace not found", still fails the
// removal, and nothing is removed.
func TestRemovalStillFailsWhenTheLookupFailsOtherwise(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		failures map[string]error
		want     error
	}{
		{name: "primary workspace lookup fails", failures: map[string]error{ownWorkspace: errWorkspaceStoreDown}, want: errWorkspaceStoreDown},
		{name: "primary workspace not found", failures: map[string]error{ownWorkspace: werrors.WorkspaceNotFound(ownWorkspace)}, want: werrors.WorkspaceNotFound(ownWorkspace)},
		{name: "extra project lookup fails with another error", failures: map[string]error{"ws-api": errWorkspaceStoreDown}, want: errWorkspaceStoreDown},
	}
	for _, tt := range tests {
		for _, useCase := range removalUseCases {
			t.Run(tt.name+"/"+useCase.name, func(t *testing.T) {
				t.Parallel()
				task, repo, projects := multiProjectTask(t, models.StatusAwaitingReview)
				worktrees := &fakeWorktree{}
				lifecycle := removalLifecycle(repo, projects, tt.failures)

				err := useCase.run(lifecycle, worktrees, task.ID)

				require.ErrorIs(t, err, tt.want)
				assert.Empty(t, worktrees.events, "a failed lookup removes nothing")
			})
		}
	}
}
