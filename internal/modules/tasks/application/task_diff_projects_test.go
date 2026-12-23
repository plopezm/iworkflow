package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// projectWorktree is the git port of a multi-project task: only the worktrees listed in existing are present.
type projectWorktree struct {
	*fakeWorktree
	existing map[string]bool
}

// Exists answers the worktrees of the test, so each repository of the container can be present or missing.
func (w projectWorktree) Exists(_ context.Context, path string) (bool, error) {
	return w.existing[path], nil
}

// projectDiffCase is one call of a per-project diff: the project asked, the worktrees present, and the port call
// expected (live or branch read, through the worktree or through the repository).
type projectDiffCase struct {
	name     string
	project  string
	existing []string
	wantLive string
	wantRead string
	wantErr  bool
}

// projectDiffCases covers the primary repository (empty project), an extra project, both with and without worktree,
// and a project the task does not have.
func projectDiffCases(demoWorktree string, apiWorktree string, branch string) []projectDiffCase {
	return []projectDiffCase{
		{name: "empty project is the primary repository with its worktree", project: "", existing: []string{demoWorktree}, wantLive: demoWorktree + "|main"},
		{name: "primary repository without worktree reads its branch", project: "", wantRead: "/repos/demo|main|" + branch},
		{name: "primary project names the primary repository", project: ownWorkspace, existing: []string{demoWorktree}, wantLive: demoWorktree + "|main"},
		{name: "extra project with its worktree reads it live with its base branch", project: "ws-api", existing: []string{apiWorktree}, wantLive: apiWorktree + "|develop"},
		{name: "extra project without worktree reads its branch from its repository", project: "ws-api", existing: []string{demoWorktree}, wantRead: "/repos/api|develop|" + branch},
		{name: "unknown project is an error", project: "ws-web", existing: []string{demoWorktree}, wantErr: true},
	}
}

// Table: GetTaskDiff.ExecuteFor reads the repository of the project it names, and refuses a project of other task.
func TestGetTaskDiffForProjectReadsTheRepositoryOfTheProject(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	demoWorktree := containerRepoPath(task.WorktreePath, "demo", ownWorkspace)
	apiWorktree := containerRepoPath(task.WorktreePath, "api", "ws-api")
	for _, tt := range projectDiffCases(demoWorktree, apiWorktree, task.Branch) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			worktrees := projectWorktree{fakeWorktree: &fakeWorktree{}, existing: existingSet(tt.existing)}

			diff, err := application.NewGetTaskDiff(multiProjectLifecycle(repo, projects), worktrees).ExecuteFor(context.Background(), task.ID, tt.project)

			assertProjectRead(t, tt.project, tt.wantErr, err, worktrees.fakeWorktree, tt.wantLive, tt.wantRead, diff)
		})
	}
}

// Table: GetTaskCommittedDiff.ExecuteFor reads the commits of the repository of the project it names.
func TestGetTaskCommittedDiffForProjectReadsTheRepositoryOfTheProject(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	demoWorktree := containerRepoPath(task.WorktreePath, "demo", ownWorkspace)
	apiWorktree := containerRepoPath(task.WorktreePath, "api", "ws-api")
	for _, tt := range projectDiffCases(demoWorktree, apiWorktree, task.Branch) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			worktrees := projectWorktree{fakeWorktree: &fakeWorktree{}, existing: existingSet(tt.existing)}

			diff, err := application.NewGetTaskCommittedDiff(multiProjectLifecycle(repo, projects), worktrees).ExecuteFor(context.Background(), task.ID, tt.project)

			if tt.wantErr {
				require.ErrorIs(t, err, werrors.InvalidTaskProject(tt.project))
				assert.Empty(t, worktrees.committedCalls)
				assert.Empty(t, worktrees.diffCalls)
				return
			}
			require.NoError(t, err)
			if tt.wantLive != "" {
				// A worktree that exists is read with its commits only, without the uncommitted changes.
				assert.Equal(t, []string{tt.wantLive}, worktrees.committedCalls)
				assert.Empty(t, worktrees.diffCalls)
				assert.Equal(t, "worktree-committed", diff.Patch)
				return
			}
			assert.Equal(t, []string{tt.wantRead}, worktrees.diffCalls)
			assert.Empty(t, worktrees.committedCalls)
			assert.Equal(t, "committed", diff.Patch)
		})
	}
}

// Execute is the primary project: it reads what ExecuteFor reads with the empty project.
func TestGetTaskDiffExecuteReadsThePrimaryRepositoryOfAMultiProjectTask(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	demoWorktree := containerRepoPath(task.WorktreePath, "demo", ownWorkspace)
	worktrees := projectWorktree{fakeWorktree: &fakeWorktree{}, existing: existingSet([]string{demoWorktree})}

	diff, err := application.NewGetTaskDiff(multiProjectLifecycle(repo, projects), worktrees).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{demoWorktree + "|main"}, worktrees.liveCalls)
	assert.Equal(t, "live", diff.Patch)
}

// A single-project task has one repository: its own worktree, with the base branch of the task.
func TestGetTaskDiffForProjectOfASingleProjectTaskKeepsItsWorktree(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	repo := newFakeRepository(task)
	worktrees := &fakeWorktree{exists: true}

	lifecycle, _ := newLifecycle(repo)
	_, err := application.NewGetTaskDiff(lifecycle, worktrees).ExecuteFor(context.Background(), task.ID, "")

	require.NoError(t, err)
	assert.Equal(t, []string{task.WorktreePath + "|" + task.BaseBranch}, worktrees.liveCalls)
}

func existingSet(paths []string) map[string]bool {
	set := make(map[string]bool, len(paths))
	for _, path := range paths {
		set[path] = true
	}
	return set
}

// assertProjectRead checks the port calls of one per-project diff against the case expectations.
func assertProjectRead(t *testing.T, project string, wantErr bool, err error, worktrees *fakeWorktree, wantLive string, wantRead string, diff models.TaskDiff) {
	t.Helper()
	if wantErr {
		require.ErrorIs(t, err, werrors.InvalidTaskProject(project))
		assert.Empty(t, worktrees.liveCalls)
		assert.Empty(t, worktrees.diffCalls)
		return
	}
	require.NoError(t, err)
	if wantLive != "" {
		assert.Equal(t, []string{wantLive}, worktrees.liveCalls)
		assert.Empty(t, worktrees.diffCalls)
		assert.Equal(t, "live", diff.Patch)
		return
	}
	assert.Equal(t, []string{wantRead}, worktrees.diffCalls)
	assert.Empty(t, worktrees.liveCalls)
	assert.Equal(t, "committed", diff.Patch)
}
