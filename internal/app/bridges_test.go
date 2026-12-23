package app

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/restart"
	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	agentsettingserrors "iworkflow/internal/modules/agent_settings/domain/errors"
	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
	codehostinginbound "iworkflow/internal/modules/code_hosting/domain/ports/inbound"
	hooksapp "iworkflow/internal/modules/task_hooks/application"
	hooksmodelserrors "iworkflow/internal/modules/task_hooks/domain/errors"
	hooksmodels "iworkflow/internal/modules/task_hooks/domain/models"
	taskserrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
	taskspersistence "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
	workspacespersistence "iworkflow/internal/modules/workspaces/infrastructure/adapters/outbound/persistence"
	workspacesdi "iworkflow/internal/modules/workspaces/infrastructure/di"
)

// noWorkspaceTasks is the workspace cascade of the tests that compose only the workspaces module: no task exists.
type noWorkspaceTasks struct{}

func (noWorkspaceTasks) DeleteAll(context.Context, workspacesmodels.WorkspaceID) error { return nil }

func (noWorkspaceTasks) HasBlocking(context.Context, workspacesmodels.WorkspaceID) (bool, error) {
	return false, nil
}

// newWorkspaces builds the workspaces module over a migrated temporary database, with no workspace.
func newWorkspaces(t *testing.T) *workspacesdi.Module {
	t.Helper()
	return workspacesdi.NewModule(workspacesdi.Deps{
		DB:      dbtest.New(t),
		HomeDir: t.TempDir(),
		Tasks:   noWorkspaceTasks{},
	})
}

// composeWithTasks composes the whole server over a migrated temporary database, so that the tasks bridges read the
// real tasks module. No agent is started.
func composeWithTasks(t *testing.T) *App {
	t.Helper()
	return composeOn(t, dbtest.New(t))
}

// composeOn composes the whole server over the database, so a test can seed rows before the composition.
func composeOn(t *testing.T, db *sql.DB) *App {
	t.Helper()
	application, err := New(context.Background(), Deps{
		DB:        db,
		Config:    NewTestConfig(t),
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		StaticDir: t.TempDir(),
		Listen:    listen.Info{Addr: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 3000)},
		Restart:   restart.NewHandle(),
	})
	require.NoError(t, err)
	return application
}

func TestWorkspaceRootsReturnNilForAnUnknownWorkspace(t *testing.T) {
	roots := &workspaceRoots{get: newWorkspaces(t).Get}

	root, err := roots.Find(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Nil(t, root)
}

func TestWorkspaceTargetsReturnNilForAnUnknownWorkspace(t *testing.T) {
	resolve := workspaceTargets(newWorkspaces(t).Get)

	target, err := resolve(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Nil(t, target)
}

// The tasks lookups find nothing for an identifier no task has, as the Rust resolvers do: the ports answer nil and no
// error, so the screens show the task as missing instead of failing.
func TestTaskLookupsFindNothingForAnUnknownTask(t *testing.T) {
	ctx := context.Background()
	application := composeWithTasks(t)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, uuid.New())
	require.NoError(t, err)
	require.Nil(t, root)

	target, err := taskTargets(application.tasks.Get)(ctx, uuid.New())
	require.NoError(t, err)
	require.Nil(t, target)

	source, err := (&taskSourceLookup{get: application.tasks.Get, workspaces: newWorkspaces(t).Get}).Find(ctx, uuid.New().String())
	require.NoError(t, err)
	require.Nil(t, source)
}

// A task identifier that is not a UUID is unknown too, not an error: the merge request panel passes raw text.
func TestTaskSourceLookupTreatsAMalformedIdentifierAsUnknown(t *testing.T) {
	application := composeWithTasks(t)
	source := &taskSourceLookup{get: application.tasks.Get, workspaces: newWorkspaces(t).Get}

	found, err := source.Find(context.Background(), "not-a-uuid")

	require.NoError(t, err)
	assert.Nil(t, found)
}

// The workspace lookup of the tasks module answers nil for an unknown or malformed identifier, and lists nothing
// when there is no workspace.
func TestTaskWorkspaceLookupFindsNothingWithoutWorkspaces(t *testing.T) {
	ctx := context.Background()
	workspaces := newWorkspaces(t)
	lookup := &taskWorkspaceLookup{get: workspaces.Get, list: workspaces.List}

	found, err := lookup.Find(ctx, uuid.New().String())
	require.NoError(t, err)
	assert.Nil(t, found)

	malformed, err := lookup.Find(ctx, "not-a-uuid")
	require.NoError(t, err)
	assert.Nil(t, malformed)

	all, err := lookup.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, all)
}

// A workspace without tasks has nothing that blocks a change of its path.
func TestWorkspaceTasksBridgeReportsNoBlockingTasksForAWorkspaceWithoutTasks(t *testing.T) {
	application := composeWithTasks(t)
	bridge := &workspaceTasksBridge{unfinished: application.tasks.WorkspaceUnfinished}

	blocked, err := bridge.HasBlocking(context.Background(), workspacesmodels.WorkspaceIDFromUUID(uuid.New()))

	require.NoError(t, err)
	assert.False(t, blocked)
}

// Deleting the tasks of a workspace that has none succeeds, so the workspace delete is not blocked by the cascade.
func TestWorkspaceTasksBridgeDeletesNothingForAWorkspaceWithoutTasks(t *testing.T) {
	application := composeWithTasks(t)
	bridge := &workspaceTasksBridge{deleteAll: application.tasks.DeleteWorkspace}

	err := bridge.DeleteAll(context.Background(), workspacesmodels.WorkspaceIDFromUUID(uuid.New()))

	require.NoError(t, err)
}

// registerRepository registers a real git repository as a workspace of the composed server.
func registerRepository(t *testing.T, application *App) workspacesmodels.Workspace {
	t.Helper()
	return registerNamed(t, application, "Proyecto")
}

// registerNamed registers a new git repository as a workspace of the given name.
func registerNamed(t *testing.T, application *App, name string) workspacesmodels.Workspace {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "-c", "user.name=iworkflow", "-c", "user.email=iworkflow@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	workspace, err := application.workspaces.Register.Execute(ctx, workspacesmodels.NewWorkspace{Name: name, Path: repo})
	require.NoError(t, err)
	return workspace
}

// runGit runs git in dir and fails the test when it does not succeed.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

// createTask creates a task through the composed tasks module. Its row is in backlog, as Create leaves it.
func createTask(t *testing.T, application *App, workspace workspacesmodels.Workspace) tasksmodels.Task {
	t.Helper()
	created, err := application.tasks.Create.Execute(context.Background(), tasksmodels.NewTask{
		WorkspaceID: workspace.ID.String(),
		Title:       "Arregla el login",
		Prompt:      "Revisa el formulario\nmás detalles",
	})
	require.NoError(t, err)
	return created.Task
}

// startTask moves the row of a task created through the composed module to the state a started task has: the branch
// and the worktree are claimed in the module's own repository. No agent runs.
func startTask(t *testing.T, application *App, task tasksmodels.Task) tasksmodels.Task {
	t.Helper()
	ctx := context.Background()
	claimed, err := application.tasks.Lifecycle.Repository().ClaimForStart(ctx, task.ID, "", "iwf/arregla-login", filepath.Join(t.TempDir(), "arregla-login"), "main")
	require.NoError(t, err)
	require.True(t, claimed)
	started, err := application.tasks.Get.Execute(ctx, task.ID)
	require.NoError(t, err)
	return started
}

// The lookups map a started task row to the fields the modules read: the worktree as the root and the target, and the
// repository, branch and prompt as the source with the workspace it belongs to.
func TestTaskLookupsMapAStartedTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, workspace))
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Equal(t, task.Title, root.Name)
	assert.Equal(t, task.WorktreePath, root.Path)

	target, err := taskTargets(application.tasks.Get)(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, workspaceUUID(t, workspace), target.WorkspaceID)
	assert.Equal(t, task.Title, target.Name)
	assert.Equal(t, task.WorktreePath, target.Path)

	source, err := (&taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get}).Find(ctx, task.ID.String())
	require.NoError(t, err)
	require.NotNil(t, source)
	assert.Equal(t, workspace.Path, source.RepoPath, "the source is the repository of the workspace")
	assert.Equal(t, "iwf/arregla-login", source.Branch)
	assert.Equal(t, "main", source.BaseBranch)
	assert.Equal(t, task.Title, source.Title)
	assert.Equal(t, task.Prompt, source.Description)
}

// A task still in backlog has no branch and no worktree yet, so none of the lookups finds it.
func TestTaskLookupsFindNothingForABacklogTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)
	require.NoError(t, err)
	assert.Nil(t, root)

	target, err := taskTargets(application.tasks.Get)(ctx, id)
	require.NoError(t, err)
	assert.Nil(t, target)

	source, err := (&taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get}).Find(ctx, task.ID.String())
	require.NoError(t, err)
	assert.Nil(t, source)
}

func workspaceUUID(t *testing.T, workspace workspacesmodels.Workspace) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(workspace.ID.String())
	require.NoError(t, err)
	return id
}

// remoteMergeCall is one call the bridge made on the code_hosting port: the method, the task and the workspace it named.
type remoteMergeCall struct {
	method      string
	taskID      string
	workspaceID string
}

// fakeRemoteMerge is the code_hosting remote merge, with the outcome or the error the test chooses. It records every
// call, so a test can check the identifiers the bridge handed to the port.
type fakeRemoteMerge struct {
	outcome codehostinginbound.RemoteMergeOutcome
	err     error
	calls   []remoteMergeCall
}

func (f *fakeRemoteMerge) MergeOpenRequest(_ context.Context, taskID string) (codehostinginbound.RemoteMergeOutcome, error) {
	f.calls = append(f.calls, remoteMergeCall{method: "MergeOpenRequest", taskID: taskID})
	return f.outcome, f.err
}

func (f *fakeRemoteMerge) MergeOpenRequestFor(_ context.Context, taskID string, workspaceID string) (codehostinginbound.RemoteMergeOutcome, error) {
	f.calls = append(f.calls, remoteMergeCall{method: "MergeOpenRequestFor", taskID: taskID, workspaceID: workspaceID})
	return f.outcome, f.err
}

func (f *fakeRemoteMerge) PreviewMergeOpenRequestFor(_ context.Context, taskID string, workspaceID string) (codehostinginbound.RemoteMergeOutcome, error) {
	f.calls = append(f.calls, remoteMergeCall{method: "PreviewMergeOpenRequestFor", taskID: taskID, workspaceID: workspaceID})
	return f.outcome, f.err
}

func (f *fakeRemoteMerge) PreviewMergeOpenRequest(_ context.Context, taskID string) (codehostinginbound.RemoteMergeOutcome, error) {
	f.calls = append(f.calls, remoteMergeCall{method: "PreviewMergeOpenRequest", taskID: taskID})
	return f.outcome, f.err
}

// Every outcome of the code_hosting merge maps to the tasks outcome of the same meaning; an outcome the tasks module
// does not know is an error, and the error of the merge passes through.
func TestRemoteMergeBridgeMapsEveryOutcome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		outcome codehostinginbound.RemoteMergeOutcome
		want    tasksoutbound.RemoteMergeOutcome
	}{
		{name: "merged on the provider", outcome: codehostinginbound.RemoteMergeMerged, want: tasksoutbound.RemoteMerged},
		{name: "no open request", outcome: codehostinginbound.RemoteMergeNoOpenRequest, want: tasksoutbound.RemoteNoOpenRequest},
		{name: "already merged on the provider", outcome: codehostinginbound.RemoteMergeAlreadyMerged, want: tasksoutbound.RemoteAlreadyMerged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bridge := &remoteMergeBridge{inner: &fakeRemoteMerge{outcome: tc.outcome}}

			got, err := bridge.MergeOpenRequest(context.Background(), "task")

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("unknown outcome", func(t *testing.T) {
		bridge := &remoteMergeBridge{inner: &fakeRemoteMerge{outcome: 99}}

		_, err := bridge.MergeOpenRequest(context.Background(), "task")

		require.ErrorContains(t, err, "unknown remote merge outcome")
	})

	t.Run("merge error passes through", func(t *testing.T) {
		failure := errors.New("provider unreachable")
		bridge := &remoteMergeBridge{inner: &fakeRemoteMerge{err: failure}}

		_, err := bridge.MergeOpenRequest(context.Background(), "task")

		require.ErrorIs(t, err, failure)
	})
}

// remoteMergeForCall is one of the workspace-scoped bridge methods, named so a table can run each of them.
type remoteMergeForCall struct {
	name string
	call func(b *remoteMergeBridge, ctx context.Context, taskID string, workspaceID string) (tasksoutbound.RemoteMergeOutcome, error)
}

// remoteMergeForCalls lists the two workspace-scoped methods of the bridge.
func remoteMergeForCalls() []remoteMergeForCall {
	return []remoteMergeForCall{
		{name: "MergeOpenRequestFor", call: func(b *remoteMergeBridge, ctx context.Context, taskID string, workspaceID string) (tasksoutbound.RemoteMergeOutcome, error) {
			return b.MergeOpenRequestFor(ctx, taskID, workspaceID)
		}},
		{name: "PreviewMergeOpenRequestFor", call: func(b *remoteMergeBridge, ctx context.Context, taskID string, workspaceID string) (tasksoutbound.RemoteMergeOutcome, error) {
			return b.PreviewMergeOpenRequestFor(ctx, taskID, workspaceID)
		}},
	}
}

// The workspace-scoped methods hand the task and the workspace to the port unchanged, and map every outcome the same
// way the plain methods do.
func TestRemoteMergeBridgeForMethodsPassTheWorkspaceAndMapEveryOutcome(t *testing.T) {
	t.Parallel()
	outcomes := []struct {
		name    string
		outcome codehostinginbound.RemoteMergeOutcome
		want    tasksoutbound.RemoteMergeOutcome
	}{
		{name: "merged on the provider", outcome: codehostinginbound.RemoteMergeMerged, want: tasksoutbound.RemoteMerged},
		{name: "no open request", outcome: codehostinginbound.RemoteMergeNoOpenRequest, want: tasksoutbound.RemoteNoOpenRequest},
		{name: "already merged on the provider", outcome: codehostinginbound.RemoteMergeAlreadyMerged, want: tasksoutbound.RemoteAlreadyMerged},
		{name: "branch differs", outcome: codehostinginbound.RemoteMergeBranchDiffers, want: tasksoutbound.RemoteBranchDiffers},
	}
	for _, method := range remoteMergeForCalls() {
		for _, tc := range outcomes {
			t.Run(method.name+" "+tc.name, func(t *testing.T) {
				fake := &fakeRemoteMerge{outcome: tc.outcome}
				bridge := &remoteMergeBridge{inner: fake}

				got, err := method.call(bridge, context.Background(), "task-1", "workspace-extra")

				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
				require.Equal(t, []remoteMergeCall{{method: method.name, taskID: "task-1", workspaceID: "workspace-extra"}}, fake.calls)
			})
		}
	}
}

// The workspace-scoped methods fail like the plain ones: an outcome the tasks module does not know is an error, and
// the error of the merge passes through.
func TestRemoteMergeBridgeForMethodsReturnUnknownOutcomesAndErrors(t *testing.T) {
	t.Parallel()
	failure := errors.New("provider unreachable")
	for _, method := range remoteMergeForCalls() {
		t.Run(method.name+" unknown outcome", func(t *testing.T) {
			bridge := &remoteMergeBridge{inner: &fakeRemoteMerge{outcome: 99}}

			_, err := method.call(bridge, context.Background(), "task-1", "workspace-extra")

			require.ErrorContains(t, err, "unknown remote merge outcome")
		})
		t.Run(method.name+" error passes through", func(t *testing.T) {
			bridge := &remoteMergeBridge{inner: &fakeRemoteMerge{err: failure}}

			got, err := method.call(bridge, context.Background(), "task-1", "workspace-extra")

			require.ErrorIs(t, err, failure)
			assert.Equal(t, tasksoutbound.RemoteMergeOutcome(0), got)
		})
	}
}

func TestTaskFileSearchFindsNothingUntilItIsBound(t *testing.T) {
	t.Parallel()
	bridge := &taskFileSearch{}

	id, err := tasksmodels.NewTaskID()
	require.NoError(t, err)

	files, err := bridge.Files(context.Background(), id, "a")

	require.NoError(t, err)
	assert.Empty(t, files)

	wsFiles, err := bridge.WorkspaceFiles(context.Background(), uuid.New().String(), "a")
	require.NoError(t, err)
	assert.Empty(t, wsFiles)
}

func TestTaskFileSearchWorkspaceFilesWithInvalidOrEmptyUUIDReturnsNil(t *testing.T) {
	t.Parallel()
	bridge := &taskFileSearch{}

	files, err := bridge.WorkspaceFiles(context.Background(), "", "a")
	require.NoError(t, err)
	assert.Empty(t, files)

	files, err = bridge.WorkspaceFiles(context.Background(), "invalid-uuid", "a")
	require.NoError(t, err)
	assert.Empty(t, files)
}

// assignHook stores a hook of the library and assigns it to a project, event and moment, the way the Hooks screen
// does. The assignment is enabled.
func assignHook(t *testing.T, application *App, workspaceID string, event hooksmodels.Event, phase hooksmodels.Phase, policy hooksmodels.FailurePolicy, hook hooksapp.SaveHookInput) {
	t.Helper()
	ctx := context.Background()
	saved, err := application.taskHooks.SaveHook.Execute(ctx, hook)
	require.NoError(t, err)
	_, err = application.taskHooks.SaveAssignment.Execute(ctx, hooksapp.SaveAssignmentInput{
		HookID: saved.ID(), WorkspaceID: workspaceID, Event: event, Phase: phase, Enabled: true, OnFailure: policy,
	})
	require.NoError(t, err)
}

// A blocking pre hook stops the start through the real hooks module: the script runs in the worktree, the task ends
// failed with the hook named, and the run record is kept for the status strip of the task.
func TestStartTaskRunsABlockingPreHookThroughTheRealHooks(t *testing.T) {
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	assignHook(t, application, workspace.ID.String(), hooksmodels.EventTaskStart, hooksmodels.PhasePre, hooksmodels.FailureBlock,
		hooksapp.SaveHookInput{Name: "always fails", Kind: hooksmodels.KindScript, Timeout: time.Minute, Script: hooksmodels.ScriptSpec{Command: "false"}})
	task := createTask(t, application, workspace)

	started, err := application.tasks.Start.Execute(ctx, task.ID)

	require.NoError(t, err)
	assert.Equal(t, tasksmodels.StatusFailed, started.Status)
	require.NotNil(t, started.Error)
	assert.Contains(t, *started.Error, "un hook previo al inicio falló")
	assert.Contains(t, *started.Error, "a hook blocked the action")
	states, err := application.taskHooks.ListTaskHookState.Execute(ctx, workspace.ID.String(), task.ID.String())
	require.NoError(t, err)
	require.Len(t, states, 1)
	require.NotNil(t, states[0].LastRun)
	assert.Equal(t, hooksmodels.RunFailed, states[0].LastRun.Status)
}

// idleTaskInWorktree moves a task created through the composed module to idle, the state of a task whose agent is
// running or was stopped. Its worktree is a real git repository, so the finish can commit the changes.
func idleTaskInWorktree(t *testing.T, application *App, task tasksmodels.Task) tasksmodels.Task {
	t.Helper()
	ctx := context.Background()
	worktree := t.TempDir()
	runGit(t, worktree, "init", "-q", "-b", "iwf/arregla-login")
	runGit(t, worktree, "-c", "user.name=iworkflow", "-c", "user.email=iworkflow@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	repository := application.tasks.Lifecycle.Repository()
	claimed, err := repository.ClaimForStart(ctx, task.ID, "", "iwf/arregla-login", worktree, "main")
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, repository.UpdateStatus(ctx, task.ID, tasksmodels.StatusIdle, nil))
	idle, err := application.tasks.Get.Execute(ctx, task.ID)
	require.NoError(t, err)
	return idle
}

// A blocking pre finish hook stops the finish through the real hooks module: Finish returns ErrHookBlocked and the task
// keeps its status, so nothing was stopped or committed.
func TestFinishTaskRunsABlockingPreHookThroughTheRealHooks(t *testing.T) {
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	assignHook(t, application, workspace.ID.String(), hooksmodels.EventTaskFinish, hooksmodels.PhasePre, hooksmodels.FailureBlock,
		hooksapp.SaveHookInput{Name: "always fails", Kind: hooksmodels.KindScript, Timeout: time.Minute, Script: hooksmodels.ScriptSpec{Command: "false"}})
	task := idleTaskInWorktree(t, application, createTask(t, application, workspace))

	err := application.tasks.Finish.Execute(ctx, task.ID)

	require.ErrorIs(t, err, taskserrors.ErrHookBlocked)
	kept, err := application.tasks.Get.Execute(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, tasksmodels.StatusIdle, kept.Status)
}

// A post finish hook runs after the task reached awaiting review: the script records the status it sees, and the finish
// returns once the script ran.
func TestFinishTaskRunsAPostHookAfterTheTransitionThroughTheRealHooks(t *testing.T) {
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	marker := filepath.Join(t.TempDir(), "post-finish-status")
	assignHook(t, application, workspace.ID.String(), hooksmodels.EventTaskFinish, hooksmodels.PhasePost, hooksmodels.FailureWarn,
		hooksapp.SaveHookInput{
			Name: "record status", Kind: hooksmodels.KindScript, Timeout: time.Minute,
			Script: hooksmodels.ScriptSpec{Command: "sh", Args: []string{"-c", `printf '%s' "$IWF_TASK_STATUS" > "$0"`, marker}},
		})
	task := idleTaskInWorktree(t, application, createTask(t, application, workspace))

	require.NoError(t, application.tasks.Finish.Execute(ctx, task.ID))

	finished, err := application.tasks.Get.Execute(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, tasksmodels.StatusAwaitingReview, finished.Status)
	written, err := os.ReadFile(marker)
	require.NoError(t, err, "the post hook ran before Finish returned")
	assert.Equal(t, string(tasksmodels.StatusAwaitingReview), string(written), "the post hook saw the status after the transition")
}

// Review advisory (g): a run left running by a process that died is closed as an error when the application starts,
// before it serves, so the status strip never shows it as running forever.
func TestStartClosesRunsLeftRunningByAPreviousProcess(t *testing.T) {
	db := dbtest.New(t)
	_, err := db.Exec(`INSERT INTO workspaces (id, name, path, base_branch, created_at) VALUES ('w1', 'one', '/tmp/one', 'main', '2026-01-01T00:00:00Z')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO tasks (id, workspace_id, title, prompt, branch, base_branch, worktree_path, status, created_at, updated_at)
		VALUES ('t1', 'w1', 't', 'p', 'b', 'main', '/tmp/wt', 'backlog', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO hooks (id, name, kind, timeout_seconds, command) VALUES ('h1', 'orphan hook', 'script', 30, 'false')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO hook_assignments (id, hook_id, workspace_id, event, phase, position, enabled, on_failure)
		VALUES ('a1', 'h1', 'w1', 'task_start', 'pre', 1, 1, 'warn')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO task_hook_runs (id, task_id, hook_id, assignment_id, hook_name, workspace_id, phase, event, status, exit_code, output, started_at, finished_at)
		VALUES ('orphan', 't1', 'h1', 'a1', 'orphan hook', 'w1', 'pre', 'task_start', 'running', 0, '', '2026-01-01T00:00:00.000000000Z', '')`)
	require.NoError(t, err)

	application := composeOn(t, db)
	var before string
	require.NoError(t, db.QueryRow(`SELECT status FROM task_hook_runs WHERE id = 'orphan'`).Scan(&before))
	assert.Equal(t, "running", before, "composing alone must not touch the runs")

	require.NoError(t, application.Start(context.Background()))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		assert.NoError(t, application.Shutdown(stopCtx))
	})

	var status, output string
	require.NoError(t, db.QueryRow(`SELECT status, output FROM task_hook_runs WHERE id = 'orphan'`).Scan(&status, &output))
	assert.Equal(t, "error", status)
	assert.Equal(t, hooksmodels.StaleRunOutput, output)
}

// Review advisory: a hook run that cannot be reconciled is logged, it does not stop the application from starting.
func TestStartContinuesWhenTheStaleHookRunsCannotBeReconciled(t *testing.T) {
	db := dbtest.New(t)
	_, err := db.Exec(`DROP TABLE task_hook_runs`)
	require.NoError(t, err)

	application := composeOn(t, db)
	require.NoError(t, application.Start(context.Background()))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		assert.NoError(t, application.Shutdown(stopCtx))
	})
}

// Review advisory: the composed application hands the agent hooks to the real agent session of the tasks module, not
// to the stand-in that refuses every session. The workspace path does not exist, so the real session stops at its
// directory check before it launches anything; the stand-in would say that no session is configured.
func TestComposedAgentHooksReachTheRealAgentSession(t *testing.T) {
	db := dbtest.New(t)
	missing := filepath.Join(t.TempDir(), "gone")
	_, err := db.Exec(`INSERT INTO workspaces (id, name, path, base_branch, created_at) VALUES ('3f2a6b1e-7c4d-4e8a-9b0c-1d2e3f4a5b6c', 'one', ?, 'main', '2026-01-01T00:00:00Z')`, missing)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO hooks (id, name, kind, timeout_seconds, prompt) VALUES ('h1', 'agent hook', 'agent', 30, 'say hello')`)
	require.NoError(t, err)

	application := composeOn(t, db)
	_, err = application.taskHooks.TestHook.Execute(context.Background(), hooksapp.TestHookInput{
		WorkspaceID: "3f2a6b1e-7c4d-4e8a-9b0c-1d2e3f4a5b6c", HookID: "h1", Event: hooksmodels.EventTaskStart, Phase: hooksmodels.PhasePre,
	})

	require.Error(t, err)
	assert.ErrorIs(t, err, hooksmodelserrors.ErrRunNotStarted)
	assert.Contains(t, err.Error(), "does not exist")
	assert.NotContains(t, err.Error(), "no agent session is configured")
}

func TestJiraTaskFinishedOnlyWhenTheWorkEndedForReview(t *testing.T) {
	t.Parallel()
	tests := map[tasksmodels.TaskStatus]bool{
		tasksmodels.StatusAwaitingReview: true,
		tasksmodels.StatusMerged:         true,
		tasksmodels.StatusRunning:        false,
		tasksmodels.StatusBacklog:        false,
		tasksmodels.StatusDiscarded:      false,
	}
	for status, want := range tests {
		assert.Equal(t, want, jiraTaskFinished(status), string(status))
	}
}

func TestTaskJiraPanelIsNotOfferedBeforeTheJiraModuleIsBound(t *testing.T) {
	t.Parallel()
	var panel taskJiraPanel

	visible, body := panel.Panel(context.Background(), "t1")

	assert.False(t, visible)
	assert.Nil(t, body)
}

// The terminal bridge carries the workspace color as the snapshot the session keeps, and only for workspaces.
func TestWorkspaceTargetsMapTheWorkspaceColor(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	workspaces := workspacesOn(t, db)
	id, err := workspacesmodels.NewWorkspaceID()
	require.NoError(t, err)
	blue := "blue"
	require.NoError(t, workspacespersistence.NewWorkspaceRepository(db).Save(ctx, workspacesmodels.Workspace{
		ID:         id,
		Name:       "Proyecto",
		Path:       "/repos/proyecto",
		BaseBranch: "main",
		CreatedAt:  time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC),
		Color:      &blue,
	}))

	target, err := workspaceTargets(workspaces.Get)(ctx, id.UUID())

	require.NoError(t, err)
	require.NotNil(t, target)
	require.Equal(t, "blue", target.Color)
	require.Equal(t, "Proyecto", target.Name)
}

// FindFor gives the source of the repository asked for: the primary workspace and an empty id are the usual source, an
// extra project has its own path and base branch with the branch of the task, and a workspace that is not a project of
// the task has no source.
func TestTaskSourceLookupFindForResolvesEachRepositoryOfAMultiProjectTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerRepository(t, application)
	extra := registerRepository(t, application)
	stranger := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	lookup := &taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get, lifecycle: application.tasks.Lifecycle}

	usual, err := lookup.Find(ctx, task.ID.String())
	require.NoError(t, err)
	empty, err := lookup.FindFor(ctx, task.ID.String(), "")
	require.NoError(t, err)
	assert.Equal(t, usual, empty, "an empty workspace is the usual source")
	ofPrimary, err := lookup.FindFor(ctx, task.ID.String(), primary.ID.String())
	require.NoError(t, err)
	assert.Equal(t, usual, ofPrimary)

	ofExtra, err := lookup.FindFor(ctx, task.ID.String(), extra.ID.String())
	require.NoError(t, err)
	require.NotNil(t, ofExtra)
	assert.Equal(t, extra.Path, ofExtra.RepoPath)
	assert.Equal(t, "develop", ofExtra.BaseBranch)
	assert.Equal(t, task.Branch, ofExtra.Branch)

	unrelated, err := lookup.FindFor(ctx, task.ID.String(), stranger.ID.String())
	require.NoError(t, err)
	assert.Nil(t, unrelated)
}

// Without a lifecycle only the primary repository is known: an extra project of the task finds nothing, while the
// primary still does.
func TestTaskSourceLookupFindForWithoutLifecycleFindsOnlyThePrimary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerRepository(t, application)
	extra := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	lookup := &taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get}

	ofPrimary, err := lookup.FindFor(ctx, task.ID.String(), primary.ID.String())
	require.NoError(t, err)
	require.NotNil(t, ofPrimary)
	assert.Equal(t, primary.Path, ofPrimary.RepoPath)

	ofExtra, err := lookup.FindFor(ctx, task.ID.String(), extra.ID.String())
	require.NoError(t, err)
	assert.Nil(t, ofExtra)
}

// A failed read of the repositories of the task is returned wrapped, not taken for an unknown project.
func TestTaskSourceLookupFindForReturnsATaskRepositoriesErrorWrapped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	primary := registerRepository(t, application)
	extra := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, primary))
	require.NoError(t, taskspersistence.NewTaskProjectRepository(db).Replace(ctx, task.ID, []tasksmodels.TaskProject{{WorkspaceID: extra.ID.String(), BaseBranch: "develop"}}))
	_, err := db.Exec(`DROP TABLE task_projects`)
	require.NoError(t, err)
	lookup := &taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get, lifecycle: application.tasks.Lifecycle}

	found, err := lookup.FindFor(ctx, task.ID.String(), extra.ID.String())

	require.Error(t, err)
	require.ErrorContains(t, err, "task repositories: ")
	assert.Nil(t, found)
}

// A task identifier that is not a UUID is unknown for the workspace-scoped lookup too.
func TestTaskSourceLookupFindForTreatsAMalformedTaskIdentifierAsUnknown(t *testing.T) {
	t.Parallel()
	application := composeWithTasks(t)
	lookup := &taskSourceLookup{get: application.tasks.Get, workspaces: newWorkspaces(t).Get, lifecycle: application.tasks.Lifecycle}

	found, err := lookup.FindFor(context.Background(), "not-a-uuid", uuid.New().String())

	require.NoError(t, err)
	assert.Nil(t, found)
}

// A failed read of the task itself is returned wrapped, for the workspace-scoped lookup as for Find.
func TestTaskSourceLookupFindForReturnsAFailedTaskReadWrapped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := dbtest.New(t)
	application := composeOn(t, db)
	task := startTask(t, application, createTask(t, application, registerRepository(t, application)))
	_, err := db.Exec(`DROP TABLE tasks`)
	require.NoError(t, err)
	lookup := &taskSourceLookup{get: application.tasks.Get, workspaces: application.workspaces.Get, lifecycle: application.tasks.Lifecycle}

	found, err := lookup.FindFor(ctx, task.ID.String(), uuid.New().String())

	require.Error(t, err)
	require.ErrorContains(t, err, "find task: ")
	assert.Nil(t, found)
}

// failingModelCatalog answers the models of every runtime with one error and no list.
type failingModelCatalog struct{ err error }

func (c failingModelCatalog) List(context.Context, agentsettingsmodels.AgentRuntime) ([]agentsettingsmodels.ModelRef, error) {
	return nil, c.err
}

// catalogWithModelsError builds the catalog bridge of a saved pi agent whose model list fails with err.
func catalogWithModelsError(err error) *agentCatalogBridge {
	pi := agentsettingsmodels.RuntimePi
	return &agentCatalogBridge{
		getSettings:  agentsettingsapp.NewGetAgentSettings(&noDefaultSettingsRepository{settings: agentsettingsmodels.AgentSettings{Runtime: &pi}}),
		modelCatalog: failingModelCatalog{err: err},
		listProfiles: agentsettingsapp.NewListProfiles(noProfileCatalog{}),
		listRuntimes: listRuntimesWith(agentsettingsmodels.RuntimePi),
	}
}

// Only a list still being loaded is pending. A stored failure or any other error keeps its behavior: no models and no
// pending flag, so the form does not poll for a list that will not come.
func TestCatalogFlagsModelsPendingOnlyWhileTheFirstListingRuns(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		err     error
		pending bool
	}{
		{name: "first listing still running", err: agentsettingserrors.ErrCatalogPending, pending: true},
		{name: "pending error wrapped", err: errors.Join(errors.New("ctx"), agentsettingserrors.ErrCatalogPending), pending: true},
		{name: "stored failure is not pending", err: agentsettingserrors.StoredCatalog("tiempo de espera agotado"), pending: false},
		{name: "other catalog failure is not pending", err: agentsettingserrors.Catalog("boom"), pending: false},
		{name: "no error", err: nil, pending: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			info, err := catalogWithModelsError(tc.err).CatalogForRuntime(context.Background(), "")

			require.NoError(t, err, "a model error never fails the catalog read")
			assert.Equal(t, tc.pending, info.ModelsPending)
			assert.Empty(t, info.Models, "no models are offered while the list is missing")
			assert.Equal(t, "pi", info.SelectedRuntime, "the runtime stays selected while its models load")
		})
	}
}
