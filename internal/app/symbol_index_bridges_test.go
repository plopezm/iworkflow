package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// recordingSymbolIndex records what the bridge tells the symbol index.
type recordingSymbolIndex struct {
	calls  []string
	loaded []string
}

func (r *recordingSymbolIndex) Prewarm(root string) { r.calls = append(r.calls, "prewarm "+root) }
func (r *recordingSymbolIndex) Loaded() []string    { return r.loaded }
func (r *recordingSymbolIndex) Changed(root string) { r.calls = append(r.calls, "changed "+root) }
func (r *recordingSymbolIndex) Release(root string) { r.calls = append(r.calls, "release "+root) }
func (r *recordingSymbolIndex) Forget(root string)  { r.calls = append(r.calls, "forget "+root) }

// taskFixture is a task of workspace ws-1 whose worktree is /wt/task, and a lookup that answers from it.
func taskFixture(t *testing.T) (tasksmodels.Task, symbolIndexLookups) {
	t.Helper()
	id, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	task := tasksmodels.Task{ID: id, WorkspaceID: "ws-1", WorktreePath: "/wt/task"}
	lookups := symbolIndexLookups{
		task: func(_ context.Context, requested tasksmodels.TaskID) (tasksmodels.Task, error) {
			if requested != id {
				return tasksmodels.Task{}, errors.New("unknown task")
			}
			return task, nil
		},
		tasksOf:       func(context.Context, string) ([]tasksmodels.Task, error) { return nil, nil },
		workspacePath: func(context.Context, string) (string, error) { return "/repo", nil },
		workspaceIDOf: func(_ context.Context, path string) (string, error) { return "ws-1", nil },
	}
	return task, lookups
}

// A task that ends signals its worktree; when its workspace has no task left, the workspace index is released.
func TestTaskEndedSignalsItsWorktreeAndReleasesAWorkspaceWithoutTasks(t *testing.T) {
	task, lookups := taskFixture(t)
	index := &recordingSymbolIndex{}
	bridge := newSymbolIndexBridge(index, lookups)

	bridge.taskEnded(task.ID)

	require.Equal(t, []string{"changed /wt/task", "release /repo"}, index.calls)
}

// A workspace that still has a task keeps its index in memory.
func TestTaskEndedKeepsTheIndexOfAWorkspaceWithTasks(t *testing.T) {
	task, lookups := taskFixture(t)
	lookups.tasksOf = func(context.Context, string) ([]tasksmodels.Task, error) {
		return []tasksmodels.Task{task}, nil
	}
	index := &recordingSymbolIndex{}

	newSymbolIndexBridge(index, lookups).taskEnded(task.ID)

	require.Equal(t, []string{"changed /wt/task"}, index.calls)
}

// A task without a worktree (in backlog) has nothing to refresh, and a removed task has no workspace it can name here.
func TestTaskEndedIgnoresATaskWithoutAWorktreeOrAMissingTask(t *testing.T) {
	task, lookups := taskFixture(t)
	task.WorktreePath = ""
	lookups.task = func(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error) { return task, nil }
	index := &recordingSymbolIndex{}
	bridge := newSymbolIndexBridge(index, lookups)
	bridge.taskEnded(task.ID)
	require.Equal(t, []string{"release /repo"}, index.calls, "only the release of an empty workspace")

	// A removed task names no workspace, so the loaded workspaces are checked: the one left without tasks is released.
	index.calls = nil
	index.loaded = []string{"/repo"}
	lookups.task = func(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error) {
		return tasksmodels.Task{}, errors.New("removed")
	}
	newSymbolIndexBridge(index, lookups).taskEnded(task.ID)
	require.Equal(t, []string{"release /repo"}, index.calls)
}

// An agent that becomes idle after a turn signals the worktree of its task.
func TestAgentIdleSignalsTheWorktreeOfTheTask(t *testing.T) {
	task, lookups := taskFixture(t)
	index := &recordingSymbolIndex{}

	newSymbolIndexBridge(index, lookups).agentIdle(task.ID)

	require.Equal(t, []string{"changed /wt/task"}, index.calls)
}

// Deleting a workspace forgets its index and deletes its file.
func TestWorkspaceDeletedForgetsItsIndex(t *testing.T) {
	_, lookups := taskFixture(t)
	index := &recordingSymbolIndex{}

	newSymbolIndexBridge(index, lookups).workspaceDeleted(context.Background(), "ws-1")

	require.Equal(t, []string{"forget /repo"}, index.calls)
}

// A task that starts prewarms the index of its workspace after the hooks ran, and a finish only signals it; before the
// hooks nothing is signalled.
func TestLifecycleHooksSignalTheWorkspaceAfterTheirPhase(t *testing.T) {
	inner := &fakeLifecycleHooks{}
	index := &recordingSymbolIndex{}
	hooks := withSymbolChanges(inner, index.Changed, index.Prewarm)

	_, err := hooks.Run(context.Background(), tasksmodels.HookRequest{Event: tasksmodels.HookEventStart, Phase: tasksmodels.HookPhasePre, WorkspacePath: "/repo"})
	require.NoError(t, err)
	require.Empty(t, index.calls)

	_, err = hooks.Run(context.Background(), tasksmodels.HookRequest{Event: tasksmodels.HookEventStart, Phase: tasksmodels.HookPhasePost, WorkspacePath: "/repo"})
	require.NoError(t, err)
	_, err = hooks.Run(context.Background(), tasksmodels.HookRequest{Event: tasksmodels.HookEventFinish, Phase: tasksmodels.HookPhasePost, WorkspacePath: "/repo"})
	require.NoError(t, err)
	require.Equal(t, []string{"prewarm /repo", "changed /repo"}, index.calls)
	require.Equal(t, 3, inner.runs, "the hooks themselves still run in every phase")
}

// fakeLifecycleHooks counts the runs it is asked for.
type fakeLifecycleHooks struct{ runs int }

var _ tasksoutbound.LifecycleHooks = (*fakeLifecycleHooks)(nil)

func (f *fakeLifecycleHooks) Run(context.Context, tasksmodels.HookRequest) (tasksmodels.HookReport, error) {
	f.runs++
	return tasksmodels.HookReport{}, nil
}
