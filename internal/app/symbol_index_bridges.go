package app

import (
	"context"
	"fmt"
	"time"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
	tasksdi "iworkflow/internal/modules/tasks/infrastructure/di"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
	workspacesdi "iworkflow/internal/modules/workspaces/infrastructure/di"
)

// symbolIndexLookupTimeout bounds the reads a signal makes. The signals run on the event worker of the tasks, so they never
// wait long.
const symbolIndexLookupTimeout time.Duration = 5 * time.Second

// symbolIndex is the part of the symbol index of the project tree that the composition root signals.
type symbolIndex interface {
	Changed(root string)
	Prewarm(root string)
	Release(root string)
	Forget(root string)
	Loaded() []string
}

// symbolIndexLookups are the reads the bridge makes of the tasks and workspaces modules.
type symbolIndexLookups struct {
	task          func(ctx context.Context, id tasksmodels.TaskID) (tasksmodels.Task, error)
	tasksOf       func(ctx context.Context, workspaceID string) ([]tasksmodels.Task, error)
	workspacePath func(ctx context.Context, workspaceID string) (string, error)
	// workspaceIDOf finds the workspace whose path is the given root. An unknown root has no identifier.
	workspaceIDOf func(ctx context.Context, path string) (string, error)
}

// newSymbolIndexLookups reads the lookups of the bridge from the tasks and workspaces modules.
func newSymbolIndexLookups(tasks *tasksdi.Module, workspaces *workspacesdi.Module) symbolIndexLookups {
	return symbolIndexLookups{
		task: tasks.Get.Execute,
		tasksOf: func(ctx context.Context, workspaceID string) ([]tasksmodels.Task, error) {
			return tasks.List.Execute(ctx, &workspaceID)
		},
		workspaceIDOf: func(ctx context.Context, path string) (string, error) {
			all, err := workspaces.List.Execute(ctx)
			if err != nil {
				return "", fmt.Errorf("list the workspaces of the symbol index: %w", err)
			}
			for _, found := range all {
				if found.Path == path {
					return found.ID.String(), nil
				}
			}
			return "", nil
		},
		workspacePath: func(ctx context.Context, workspaceID string) (string, error) {
			id, err := workspacesmodels.ParseWorkspaceID(workspaceID)
			if err != nil {
				return "", fmt.Errorf("parse the workspace of the symbol index: %w", err)
			}
			found, err := workspaces.Get.Execute(ctx, id)
			if err != nil {
				return "", fmt.Errorf("read the workspace of the symbol index: %w", err)
			}
			return found.Path, nil
		},
	}
}

// symbolIndexBridge turns the changes of the tasks and workspaces modules into signals of the symbol index. The modules
// never see the index: the composition root registers these listeners. Every signal is a change notice; the index does the
// rest after its debounce.
type symbolIndexBridge struct {
	index   symbolIndex
	lookups symbolIndexLookups
}

// newSymbolIndexBridge builds the bridge over index and the lookups.
func newSymbolIndexBridge(index symbolIndex, lookups symbolIndexLookups) *symbolIndexBridge {
	return &symbolIndexBridge{index: index, lookups: lookups}
}

// taskEnded is the listener of the end of a task (finished, merged, discarded, reset, or removed). A task that still exists
// signals its worktree, and a workspace left without tasks releases its index. A removed task names no workspace here, so
// its index is left to the idle release.
func (b *symbolIndexBridge) taskEnded(id tasksmodels.TaskID) {
	ctx, cancel := context.WithTimeout(context.Background(), symbolIndexLookupTimeout)
	defer cancel()
	task, err := b.lookups.task(ctx, id)
	if err != nil {
		// A removed task is gone from the tasks before this runs, so its workspace is found among the loaded indexes.
		b.releaseLoadedWithoutTasks(ctx)
		return
	}
	if task.WorktreePath != "" {
		b.index.Changed(task.WorktreePath)
	}
	b.releaseIfEmpty(ctx, task.WorkspaceID)
}

// releaseLoadedWithoutTasks releases each loaded index whose workspace has no task left.
func (b *symbolIndexBridge) releaseLoadedWithoutTasks(ctx context.Context) {
	for _, root := range b.index.Loaded() {
		workspaceID, err := b.lookups.workspaceIDOf(ctx, root)
		if err != nil || workspaceID == "" {
			continue
		}
		b.releaseIfEmpty(ctx, workspaceID)
	}
}

// agentIdle is the listener of a task that becomes idle after its agent's turn: its worktree changed while the turn ran.
func (b *symbolIndexBridge) agentIdle(id tasksmodels.TaskID) {
	ctx, cancel := context.WithTimeout(context.Background(), symbolIndexLookupTimeout)
	defer cancel()
	task, err := b.lookups.task(ctx, id)
	if err != nil || task.WorktreePath == "" {
		return
	}
	b.index.Changed(task.WorktreePath)
}

// workspaceDeleted is called once the tasks of a workspace are deleted, while the workspace still exists: its index is
// forgotten and its file deleted.
func (b *symbolIndexBridge) workspaceDeleted(ctx context.Context, workspaceID string) {
	bounded, cancel := context.WithTimeout(ctx, symbolIndexLookupTimeout)
	defer cancel()
	path, err := b.lookups.workspacePath(bounded, workspaceID)
	if err != nil || path == "" {
		return
	}
	b.index.Forget(path)
}

// releaseIfEmpty releases the index of a workspace that has no task left.
func (b *symbolIndexBridge) releaseIfEmpty(ctx context.Context, workspaceID string) {
	left, err := b.lookups.tasksOf(ctx, workspaceID)
	if err != nil || len(left) > 0 {
		return
	}
	path, err := b.lookups.workspacePath(ctx, workspaceID)
	if err != nil || path == "" {
		return
	}
	b.index.Release(path)
}

// symbolHooks runs the lifecycle hooks of the tasks and, after the post phase of a start or a finish, signals the repository
// of the workspace: a start prewarms its index (the worktree of the new task is checked out by then), a finish only changes it.
type symbolHooks struct {
	inner   tasksoutbound.LifecycleHooks
	changed func(root string)
	prewarm func(root string)
}

// withSymbolChanges wraps the lifecycle hooks of the tasks so that their post phase signals the workspace of the request.
func withSymbolChanges(inner tasksoutbound.LifecycleHooks, changed func(root string), prewarm func(root string)) tasksoutbound.LifecycleHooks {
	return symbolHooks{inner: inner, changed: changed, prewarm: prewarm}
}

// Run runs the hooks and reports their outcome unchanged; a post phase also signals the workspace.
func (h symbolHooks) Run(ctx context.Context, req tasksmodels.HookRequest) (tasksmodels.HookReport, error) {
	report, err := h.inner.Run(ctx, req)
	if req.Phase == tasksmodels.HookPhasePost && req.WorkspacePath != "" {
		if req.Event == tasksmodels.HookEventStart {
			h.prewarm(req.WorkspacePath)
		} else {
			h.changed(req.WorkspacePath)
		}
	}
	if err != nil {
		return report, fmt.Errorf("run the lifecycle hooks: %w", err)
	}
	return report, nil
}
