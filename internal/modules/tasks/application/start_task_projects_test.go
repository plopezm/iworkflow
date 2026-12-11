package application_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// multiProjectLifecycle builds the lifecycle over the workspaces of relatedWorkspaces() and the given editable projects.
func multiProjectLifecycle(repo *fakeRepository, projects *fakeTaskProjects) *application.TaskLifecycle {
	lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, relatedWorkspaces(), clock)
	lifecycle.SetTaskProjects(projects)
	return lifecycle
}

// containerRepoPath is where the repository of a workspace lives inside the container of a task.
func containerRepoPath(container string, name string, workspaceID string) string {
	return filepath.Join(container, models.WorkspaceDirName(name, workspaceID))
}

// A task with one extra project gets one worktree per repository, all inside the container; the agent starts in the
// container and the prompt lists the projects.
func TestStartTaskCreatesOneWorktreePerProjectInsideTheContainer(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "develop"}}
	fx.lifecycle = multiProjectLifecycle(fx.repo, projects)

	started, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	container := started.WorktreePath
	require.Len(t, fx.worktrees.created, 2)
	assert.Equal(t, worktreeCreate{
		repo:   "/repos/demo",
		base:   "main",
		branch: started.Branch,
		path:   containerRepoPath(container, "demo", ownWorkspace),
	}, fx.worktrees.created[0])
	assert.Equal(t, worktreeCreate{
		repo:   "/repos/api",
		base:   "develop",
		branch: started.Branch,
		path:   containerRepoPath(container, "api", "ws-api"),
	}, fx.worktrees.created[1])
	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, container, fx.runtime.started[0].cwd, "the agent starts in the container")
	prompt := promptOf(t, fx.runtime.sent)
	assert.Contains(t, prompt.Message, "## Projects")
	assert.Contains(t, prompt.Message, "`"+models.WorkspaceDirName("api", "ws-api")+"` -> `"+containerRepoPath(container, "api", "ws-api")+"`")
	assert.Contains(t, prompt.Message, "base `develop`")
	assert.Empty(t, fx.worktrees.containerRemoved, "a successful start removes nothing")
}

// When a later repository cannot get its worktree, the ones already created are removed with the branch, then the
// container; the task goes back to backlog and the creation error is returned.
func TestStartTaskRollsBackEveryWorktreeAndTheContainerWhenAProjectFails(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "develop"}}
	fx.lifecycle = multiProjectLifecycle(fx.repo, projects)
	fx.worktrees.createErrByRepo = map[string]error{"/repos/api": werrors.Git("no space left")}

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.Git("no space left"))
	require.Len(t, fx.worktrees.created, 2, "the failing repository was attempted after the first one was created")
	container := filepath.Dir(fx.worktrees.created[0].path)
	branch := fx.worktrees.created[0].branch
	assert.Equal(t, []string{"/repos/demo|" + containerRepoPath(container, "demo", ownWorkspace) + "|" + branch}, fx.worktrees.removed)
	assert.Equal(t, []string{"remove|" + containerRepoPath(container, "demo", ownWorkspace), "container|" + container}, fx.worktrees.events)
	assert.Equal(t, []string{container}, fx.worktrees.containerRemoved)
	assert.Equal(t, 1, fx.repo.reverts)
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A task with no extra project starts exactly as before: the same Create arguments, and no container is ever removed,
// also when its creation fails. A stored empty list counts as no extra project.
func TestStartTaskSingleProjectNeverRemovesAContainer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		projects *fakeTaskProjects
		fail     bool
	}{
		{name: "no projects store", projects: nil},
		{name: "empty projects store", projects: newFakeTaskProjects()},
		{name: "creation fails", projects: nil, fail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			task := newTask(models.StatusBacklog)
			fx := newStartFixture(task)
			if tt.projects != nil {
				fx.lifecycle = multiProjectLifecycle(fx.repo, tt.projects)
			}
			if tt.fail {
				fx.worktrees.createErr = werrors.Git("no space left")
			}

			started, err := fx.start(newUUID).Execute(context.Background(), task.ID)

			if tt.fail {
				require.ErrorIs(t, err, werrors.Git("no space left"))
			} else {
				require.NoError(t, err)
			}
			require.Len(t, fx.worktrees.created, 1)
			assert.Equal(t, "/repos/demo", fx.worktrees.created[0].repo)
			assert.Equal(t, "main", fx.worktrees.created[0].base)
			assert.Empty(t, fx.worktrees.containerRemoved)
			if tt.fail {
				assert.Empty(t, fx.worktrees.removed, "nothing was created, so nothing is removed")
				assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
			} else {
				assert.Equal(t, started.WorktreePath, fx.worktrees.created[0].path, "the single worktree is the task folder")
				assert.Equal(t, models.StatusStarting, started.Status)
				assert.NotContains(t, promptOf(t, fx.runtime.sent).Message, "## Projects")
			}
		})
	}
}

// A base branch missing in one project fails the start with its name before any worktree is created, so there is
// nothing to roll back and the task goes back to backlog.
func TestStartTaskRejectsAMissingBaseBranchBeforeCreatingAnyWorktree(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "origin/develop"}}
	fx.lifecycle = multiProjectLifecycle(fx.repo, projects)
	fx.worktrees.missingBranches = map[string]bool{"/repos/api|origin/develop": true}

	_, err := fx.start(newUUID).Execute(context.Background(), task.ID)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "origin/develop")
	assert.Contains(t, err.Error(), "/repos/api")
	assert.Empty(t, fx.worktrees.created, "no worktree is created when a base branch is missing")
	assert.Empty(t, fx.worktrees.containerRemoved)
}
