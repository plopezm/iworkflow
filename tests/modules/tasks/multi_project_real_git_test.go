package tasks_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
)

// The multi-project lifecycle run end to end with real git and the real sqlite repositories: two repositories, one
// task with an extra project, started, finished, merged, discarded and merged again after a conflict. Only the agent
// is a fake: it starts no process, it records the folder it was started in and the prompt it was sent.
// It runs without t.Parallel because newGitRepository isolates the git configuration.

// multiProjectRuntime is the agent runtime of these tests. It reports the agent alive until it is stopped.
type multiProjectRuntime struct {
	running bool
	stops   int
	cwd     string
	prompt  string
}

var _ outbound.AgentRuntime = (*multiProjectRuntime)(nil)

func (r *multiProjectRuntime) Start(_ context.Context, _ models.TaskID, cwd string, _ bool, _ models.LaunchOptions, _ inbound.AgentEventSink) error {
	r.cwd = cwd
	r.running = true
	return nil
}

func (r *multiProjectRuntime) Send(_ context.Context, _ models.TaskID, command models.AgentCommand) error {
	prompt, ok := command.(models.PromptCommand)
	if !ok {
		return fmt.Errorf("unexpected agent command %T", command)
	}
	r.prompt = prompt.Message
	return nil
}

func (r *multiProjectRuntime) Stop(_ context.Context, _ models.TaskID) error {
	r.running = false
	r.stops++
	return nil
}

func (r *multiProjectRuntime) StopAll(context.Context) {
	r.running = false
}

func (r *multiProjectRuntime) IsRunning(context.Context, models.TaskID) bool {
	return r.running
}

func (r *multiProjectRuntime) Subagents(context.Context, models.TaskID) []models.SubagentTask {
	return nil
}

func (r *multiProjectRuntime) Capabilities(models.TaskID) models.AgentCapabilities {
	return models.AgentCapabilities{}
}

func (r *multiProjectRuntime) RuntimeCapabilities(*models.RuntimeID) models.AgentCapabilities {
	return models.AgentCapabilities{}
}

// multiProjectSink drops the agent events: these tests do not read them.
type multiProjectSink struct{}

func (multiProjectSink) Handle(context.Context, models.TaskID, models.AgentEvent) {}

// staticLaunchSettings launches every task with the default options.
type staticLaunchSettings struct{}

func (staticLaunchSettings) Prepare(context.Context, string, models.TaskAgentOptions) (models.LaunchOptions, error) {
	return models.LaunchOptions{}, nil
}

// silentPublisher drops the task events.
type silentPublisher struct{}

func (silentPublisher) Publish(models.TaskEvent) {}

// absentProbe reports that no related project has codegraph or engram. The tests have no related projects.
type absentProbe struct{}

func (absentProbe) HasCodegraph(context.Context, string) bool { return false }

func (absentProbe) EngramAvailable(context.Context) bool { return false }

// multiProjectStorage has no attachment files: the tasks of these tests carry no images.
type multiProjectStorage struct {
	outbound.AttachmentStorage
}

func (multiProjectStorage) DeleteTaskDir(context.Context, models.TaskID) error { return nil }

// multiProjectFixture wires the use cases the way the composition root does, over real git and the real repositories.
// The primary repository is the workspace of the task; the extra one has a develop branch with one commit main lacks.
type multiProjectFixture struct {
	repo        *Repo
	primaryRepo string
	extraRepo   string
	primaryID   string
	extraID     string
	adapter     *git.WorktreeAdapter
	runtime     *multiProjectRuntime
	lifecycle   *application.TaskLifecycle
	start       *application.StartTask
	create      *application.CreateTask
	finish      *application.FinishTask
	merge       *application.MergeTask
	discard     *application.DiscardTask
	reset       *application.ResetTask
}

func newMultiProjectFixture(t *testing.T) multiProjectFixture {
	t.Helper()
	primaryRepo := newGitRepository(t)
	extraRepo := newGitRepository(t)
	gitCmd(t, extraRepo, "checkout", "-q", "-b", "develop")
	writeFile(t, extraRepo, "develop.txt", "desde develop\n")
	gitCmd(t, extraRepo, "add", ".")
	gitCmd(t, extraRepo, "commit", "-q", "-m", "develop: añade develop.txt")
	gitCmd(t, extraRepo, "checkout", "-q", "main")

	repo := newRepo(t)
	primaryID := insertWorkspace(t, repo.DB, primaryRepo)
	extraID := insertWorkspace(t, repo.DB, extraRepo)
	adapter, _ := newAdapter(t)
	// Registered after newAdapter, so it runs before the temporary root is removed: a background purge must not race it.
	t.Cleanup(func() { adapter.WaitForCleanup(bg()) })

	runtime := &multiProjectRuntime{}
	uuidGenerator := application.UUIDGenerator(uuid.NewRandom)
	attachments := repo.Attachments
	storage := multiProjectStorage{}
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)
	lifecycle.SetTaskProjects(repo.Projects)
	related := application.NewPrepareRelatedLaunch(
		application.NewListTaskRelatedProjects(repo.RelatedProjects, workspaceLookup{repo: repo}),
		absentProbe{},
	)
	start := application.NewStartTask(lifecycle, adapter, runtime, staticLaunchSettings{}, multiProjectSink{},
		attachments, storage, related, uuidGenerator, repo.clock.Now)
	create := application.NewCreateTask(lifecycle, adapter, start, attachments, repo.RelatedProjects, storage,
		uuidGenerator, repo.clock.Now)
	create.SetTaskProjects(repo.Projects)

	return multiProjectFixture{
		repo:        repo,
		primaryRepo: primaryRepo,
		extraRepo:   extraRepo,
		primaryID:   primaryID,
		extraID:     extraID,
		adapter:     adapter,
		runtime:     runtime,
		lifecycle:   lifecycle,
		start:       start,
		create:      create,
		finish:      application.NewFinishTask(lifecycle, adapter, runtime, application.NewAttachmentCleanup(attachments, storage)),
		merge:       application.NewMergeTask(lifecycle, adapter, nil, nil),
		discard:     application.NewDiscardTask(lifecycle, adapter, runtime),
		reset:       application.NewResetTask(lifecycle, adapter, runtime),
	}
}

// createAndStart creates a task whose extra project starts from develop, and starts it. The start leaves it starting.
func (f multiProjectFixture) createAndStart(t *testing.T) models.Task {
	t.Helper()
	ctx := bg()
	created, err := f.create.Execute(ctx, models.NewTask{
		WorkspaceID: f.primaryID,
		Title:       "multi proyecto",
		Prompt:      "cambia ambos repositorios",
		Projects:    []models.TaskProject{{WorkspaceID: f.extraID, BaseBranch: "develop"}},
	})
	require.NoError(t, err)
	started, err := f.start.Execute(ctx, created.Task.ID)
	require.NoError(t, err)
	require.Nil(t, started.Error, "the start must not fail")
	require.Equal(t, models.StatusStarting, started.Status)
	return found(t, f.repo, created.Task.ID)
}

// markRunning moves the task to running as the first event of the agent does. The fake agent emits no events, and
// the finish only accepts a running task.
func (f multiProjectFixture) markRunning(t *testing.T, id models.TaskID) {
	t.Helper()
	require.NoError(t, f.lifecycle.Transition(bg(), id, models.StatusRunning, nil))
}

// worktreeOf is the folder of the worktree of a repository inside the container of a task.
func (f multiProjectFixture) worktreeOf(container string, workspaceID string) string {
	return filepath.Join(container, models.WorkspaceDirName("demo", workspaceID))
}

// assertStarted checks on disk and in the store what a started multi-project task looks like.
func (f multiProjectFixture) assertStarted(t *testing.T, task models.Task) {
	t.Helper()
	container := task.WorktreePath
	primaryWT := f.worktreeOf(container, f.primaryID)
	extraWT := f.worktreeOf(container, f.extraID)

	require.DirExists(t, container)
	entries, err := os.ReadDir(container)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.ElementsMatch(t, []string{filepath.Base(primaryWT), filepath.Base(extraWT)}, names,
		"the container holds exactly one worktree folder per repository, named after its workspace")

	// Each folder is its own git worktree on the task branch.
	assert.Equal(t, realDir(t, primaryWT), gitCmd(t, primaryWT, "rev-parse", "--show-toplevel"))
	assert.Equal(t, realDir(t, extraWT), gitCmd(t, extraWT, "rev-parse", "--show-toplevel"))
	assert.Equal(t, task.Branch, gitCmd(t, primaryWT, "branch", "--show-current"))
	assert.Equal(t, task.Branch, gitCmd(t, extraWT, "branch", "--show-current"))

	// The primary starts from main and the extra project from develop, with no commit of the task yet.
	assert.Equal(t, gitCmd(t, f.primaryRepo, "rev-parse", "main"), gitCmd(t, primaryWT, "rev-parse", "HEAD"))
	developSHA := gitCmd(t, f.extraRepo, "rev-parse", "develop")
	assert.Equal(t, developSHA, gitCmd(t, extraWT, "rev-parse", "HEAD"))
	_, err = gitRunExit(t, extraWT, "merge-base", "--is-ancestor", developSHA, "HEAD")
	assert.NoError(t, err, "the extra worktree contains the develop commit")

	// The agent is started in the container and told about both projects.
	assert.Equal(t, container, f.runtime.cwd)
	assert.Contains(t, f.runtime.prompt, "## Projects")
	assert.Contains(t, f.runtime.prompt, primaryWT)
	assert.Contains(t, f.runtime.prompt, extraWT)

	// The row keeps the container as its worktree path, with one branch shared by every repository.
	assert.Equal(t, models.StatusStarting, task.Status)
	assert.Equal(t, container, task.WorktreePath)
	assert.Equal(t, "main", task.BaseBranch)
	assert.NotEmpty(t, task.Branch)
}

// writeFile writes a file in dir.
func writeFile(t *testing.T, dir string, name string, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
}

// worktreeCount returns how many worktrees the repository lists, the main checkout included.
func worktreeCount(t *testing.T, repo string) int {
	t.Helper()
	count := 0
	for _, line := range strings.Split(gitCmd(t, repo, "worktree", "list", "--porcelain"), "\n") {
		if strings.HasPrefix(line, "worktree ") {
			count++
		}
	}
	return count
}

// branchExists reports whether the repository has the local branch.
func branchExists(t *testing.T, repo string, branch string) bool {
	t.Helper()
	return gitCmd(t, repo, "branch", "--list", branch) != ""
}

// TestMultiProjectRealGitLifecycleMergesEveryRepo runs start, finish and merge over two real repositories.
func TestMultiProjectRealGitLifecycleMergesEveryRepo(t *testing.T) {
	f := newMultiProjectFixture(t)
	task := f.createAndStart(t)
	f.assertStarted(t, task)
	container := task.WorktreePath
	primaryWT := f.worktreeOf(container, f.primaryID)
	extraWT := f.worktreeOf(container, f.extraID)
	ctx := bg()

	f.markRunning(t, task.ID)
	writeFile(t, primaryWT, "primary.txt", "desde la tarea\n")
	writeFile(t, extraWT, "extra.txt", "desde la tarea\n")
	require.NoError(t, f.finish.Execute(ctx, task.ID))

	// Finish commits every repository on the task branch.
	assert.Equal(t, models.StatusAwaitingReview, found(t, f.repo, task.ID).Status)
	message := "pi: " + task.Title
	assert.Equal(t, message, gitCmd(t, f.primaryRepo, "log", "-1", "--format=%s", task.Branch))
	assert.Equal(t, message, gitCmd(t, f.extraRepo, "log", "-1", "--format=%s", task.Branch))
	assert.Equal(t, "1", gitCmd(t, f.primaryRepo, "rev-list", "--count", "main.."+task.Branch))
	assert.Equal(t, "1", gitCmd(t, f.extraRepo, "rev-list", "--count", "develop.."+task.Branch))

	taskInPrimary := gitCmd(t, f.primaryRepo, "rev-parse", task.Branch)
	taskInExtra := gitCmd(t, f.extraRepo, "rev-parse", task.Branch)
	outcome, err := f.merge.Execute(ctx, task.ID)
	require.NoError(t, err)
	assert.False(t, outcome.Conflict)

	// Each base branch now contains the task commit of its own repository.
	_, err = gitRunExit(t, f.primaryRepo, "merge-base", "--is-ancestor", taskInPrimary, "main")
	assert.NoError(t, err, "main of the primary contains the task commit")
	_, err = gitRunExit(t, f.extraRepo, "merge-base", "--is-ancestor", taskInExtra, "develop")
	assert.NoError(t, err, "develop of the extra contains the task commit")
	assert.Equal(t, "desde la tarea", gitCmd(t, f.extraRepo, "show", "develop:extra.txt"))
	assert.Equal(t, "desde la tarea", gitCmd(t, f.primaryRepo, "show", "main:primary.txt"))

	// Afterwards the status is merged and nothing of the task is left on disk or in git.
	assert.Equal(t, models.StatusMerged, found(t, f.repo, task.ID).Status)
	assert.NoDirExists(t, container)
	assert.NoDirExists(t, primaryWT)
	assert.NoDirExists(t, extraWT)
	for _, repo := range []string{f.primaryRepo, f.extraRepo} {
		assert.Equal(t, 1, worktreeCount(t, repo), "only the main checkout of %s is left", repo)
		assert.False(t, branchExists(t, repo, task.Branch), "the task branch of %s is deleted", repo)
	}
}

// TestMultiProjectRealGitDiscardRemovesEveryRepo discards a started task and leaves both repositories clean.
func TestMultiProjectRealGitDiscardRemovesEveryRepo(t *testing.T) {
	f := newMultiProjectFixture(t)
	task := f.createAndStart(t)
	f.markRunning(t, task.ID)
	container := task.WorktreePath
	primaryWT := f.worktreeOf(container, f.primaryID)
	extraWT := f.worktreeOf(container, f.extraID)
	writeFile(t, primaryWT, "primary.txt", "trabajo sin commit\n")

	require.NoError(t, f.discard.Execute(bg(), task.ID))

	assert.Equal(t, 1, f.runtime.stops, "the running agent is stopped once")
	assert.Equal(t, models.StatusDiscarded, found(t, f.repo, task.ID).Status)
	assert.NoDirExists(t, primaryWT)
	assert.NoDirExists(t, extraWT)
	assert.NoDirExists(t, container)
	for _, repo := range []string{f.primaryRepo, f.extraRepo} {
		assert.Equal(t, 1, worktreeCount(t, repo), "only the main checkout of %s is left", repo)
		assert.False(t, branchExists(t, repo, task.Branch), "the task branch of %s is deleted", repo)
	}
}

// TestMultiProjectRealGitConflictInExtraThenResolveAndMerge stops the merge at the extra repository, then resolves the
// conflict in its worktree and merges again. The primary is merged once and never again.
func TestMultiProjectRealGitConflictInExtraThenResolveAndMerge(t *testing.T) {
	f := newMultiProjectFixture(t)
	task := f.createAndStart(t)
	f.markRunning(t, task.ID)
	container := task.WorktreePath
	primaryWT := f.worktreeOf(container, f.primaryID)
	extraWT := f.worktreeOf(container, f.extraID)
	ctx := bg()

	// The task changes README.md in the extra project; develop changes the same file after the task started.
	writeFile(t, primaryWT, "primary.txt", "desde la tarea\n")
	writeFile(t, extraWT, "README.md", "desde la tarea\n")
	require.NoError(t, f.finish.Execute(ctx, task.ID))
	gitCmd(t, f.extraRepo, "checkout", "-q", "develop")
	writeFile(t, f.extraRepo, "README.md", "desde develop\n")
	gitCmd(t, f.extraRepo, "commit", "-qam", "develop: cambia README")
	gitCmd(t, f.extraRepo, "checkout", "-q", "main")

	// First merge: the primary is integrated, the extra one conflicts and the task waits in conflict.
	outcome, err := f.merge.Execute(ctx, task.ID)
	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Equal(t, []string{"README.md"}, outcome.Files)
	conflicted := found(t, f.repo, task.ID)
	assert.Equal(t, models.StatusConflict, conflicted.Status)
	require.NotNil(t, conflicted.Error)
	// The note names the repository that stopped and the ones integrated; pending are only those after it, and the
	// extra project is the last one, so none is pending.
	assert.Contains(t, *conflicted.Error, "conflictos en "+filepath.Base(extraWT)+": README.md")
	assert.Contains(t, *conflicted.Error, "Integradas: "+filepath.Base(primaryWT)+".")
	assert.Contains(t, *conflicted.Error, "Pendientes: ninguna")
	_, err = gitRunExit(t, f.primaryRepo, "merge-base", "--is-ancestor", gitCmd(t, f.primaryRepo, "rev-parse", task.Branch), "main")
	assert.NoError(t, err, "the primary is already merged")
	assert.Equal(t, "desde develop", gitCmd(t, f.extraRepo, "show", "develop:README.md"), "the extra base is left as it was")
	assert.Empty(t, gitCmd(t, f.extraRepo, "status", "--porcelain"), "the extra base is left clean")

	// Nothing is removed by a conflict: the container, the extra worktree and its branch are intact.
	assert.DirExists(t, container)
	assert.DirExists(t, extraWT)
	assert.True(t, branchExists(t, f.extraRepo, task.Branch))

	// Resolve the conflict in the extra worktree: bring develop into the task branch and commit the resolution.
	_, err = gitRunExit(t, extraWT, "merge", "--no-edit", "develop")
	require.Error(t, err, "merging develop into the task branch conflicts")
	writeFile(t, extraWT, "README.md", "resuelto\n")
	gitCmd(t, extraWT, "add", "README.md")
	gitCmd(t, extraWT, "commit", "-q", "--no-edit")
	assert.Empty(t, gitCmd(t, extraWT, "status", "--porcelain"))

	// Second merge: the primary is not merged again, the extra one is, and everything is cleaned up.
	outcome, err = f.merge.Execute(ctx, task.ID)
	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, models.StatusMerged, found(t, f.repo, task.ID).Status)
	assert.Equal(t, "resuelto", gitCmd(t, f.extraRepo, "show", "develop:README.md"))
	assert.Equal(t, "1", gitCmd(t, f.primaryRepo, "rev-list", "--count", "--merges", "--grep=Merge tarea", "main"),
		"the primary got one merge commit across both attempts")
	assert.NoDirExists(t, container)
	assert.NoDirExists(t, primaryWT)
	assert.NoDirExists(t, extraWT)
	for _, repo := range []string{f.primaryRepo, f.extraRepo} {
		assert.Equal(t, 1, worktreeCount(t, repo), "only the main checkout of %s is left", repo)
		assert.False(t, branchExists(t, repo, task.Branch), "the task branch of %s is deleted", repo)
	}
}

// assertNothingLeft checks that a task left nothing on disk or in git: no container, no worktree, no branch.
func (f multiProjectFixture) assertNothingLeft(t *testing.T, task models.Task) {
	t.Helper()
	container := task.WorktreePath
	assert.NoDirExists(t, f.worktreeOf(container, f.primaryID))
	assert.NoDirExists(t, f.worktreeOf(container, f.extraID))
	assert.NoDirExists(t, container)
	for _, repo := range []string{f.primaryRepo, f.extraRepo} {
		assert.Equal(t, 1, worktreeCount(t, repo), "only the main checkout of %s is left", repo)
		assert.False(t, branchExists(t, repo, task.Branch), "the task branch of %s is deleted", repo)
	}
}

// TestMultiProjectRealGitResetOfARunningTaskReturnsItToBacklogAndItCanStartAgain resets a started task: the agent is
// stopped, every repository loses its worktree and branch together with the container, the task is back in backlog
// with its projects, and starting it again builds the container again from the chosen base branches.
func TestMultiProjectRealGitResetOfARunningTaskReturnsItToBacklogAndItCanStartAgain(t *testing.T) {
	f := newMultiProjectFixture(t)
	task := f.createAndStart(t)
	f.markRunning(t, task.ID)
	writeFile(t, f.worktreeOf(task.WorktreePath, f.primaryID), "primary.txt", "trabajo sin commit\n")
	writeFile(t, f.worktreeOf(task.WorktreePath, f.extraID), "extra.txt", "trabajo sin commit\n")

	require.NoError(t, f.reset.Execute(bg(), task.ID))

	assert.Equal(t, 1, f.runtime.stops, "the running agent is stopped once")
	reset := found(t, f.repo, task.ID)
	assert.Equal(t, models.StatusBacklog, reset.Status)
	f.assertNothingLeft(t, task)
	projects, err := f.repo.Projects.ListByTask(bg(), task.ID)
	require.NoError(t, err)
	require.Len(t, projects, 1, "the extra project stays with the task")
	assert.Equal(t, f.extraID, projects[0].WorkspaceID)
	assert.Equal(t, "develop", projects[0].BaseBranch)

	// It can start again, and the extra project comes from develop once more.
	again, err := f.start.Execute(bg(), task.ID)
	require.NoError(t, err)
	require.Nil(t, again.Error, "the second start must not fail")
	restarted := found(t, f.repo, task.ID)
	f.assertStarted(t, restarted)
}

// TestMultiProjectRealGitResetOfADiscardedTaskIsHarmless resets a task that was discarded first: its worktrees are
// already gone, so the removal tolerates what is missing and the task still returns to backlog.
func TestMultiProjectRealGitResetOfADiscardedTaskIsHarmless(t *testing.T) {
	f := newMultiProjectFixture(t)
	task := f.createAndStart(t)
	f.markRunning(t, task.ID)
	require.NoError(t, f.discard.Execute(bg(), task.ID))
	require.Equal(t, models.StatusDiscarded, found(t, f.repo, task.ID).Status)
	f.assertNothingLeft(t, task)

	require.NoError(t, f.reset.Execute(bg(), task.ID))

	assert.Equal(t, models.StatusBacklog, found(t, f.repo, task.ID).Status)
	f.assertNothingLeft(t, task)
}
