//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// FinishTask closes the agent, consolidates the pending changes into a commit and leaves the task ready for
// manual review. The worktree and the branch are kept for the review. The attachments of the task are cleaned up
// afterwards, best effort. When the consolidation fails, the task is rolled back (see rollback) with the error text.
type FinishTask struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
	runtime   outbound.AgentRuntime
	cleanup   *AttachmentCleanup
	// hooks are the optional lifecycle hooks around the finish. Nil runs none.
	hooks outbound.LifecycleHooks
	// closer lists and closes the processes that use the worktree files. Nil lists and closes none.
	closer outbound.WorktreeProcessCloser
	// resultSync brings the work of a remote task back to the master once it is committed on the node. Nil brings nothing
	// back, as before the relay mode.
	resultSync *NodeResultSync

	// mu guards inFlight. It is never held while the hooks run or the agent is stopped.
	mu       sync.Mutex
	inFlight map[models.TaskID]struct{}
}

// NewFinishTask builds the use case on its ports.
func NewFinishTask(lifecycle *TaskLifecycle, worktrees outbound.Worktree, runtime outbound.AgentRuntime, cleanup *AttachmentCleanup) *FinishTask {
	return &FinishTask{
		lifecycle: lifecycle,
		worktrees: worktrees,
		runtime:   runtime,
		cleanup:   cleanup,
		inFlight:  make(map[models.TaskID]struct{}),
	}
}

// SetLifecycleHooks sets the hooks run before and after the finish. Nil, the default, runs none.
func (u *FinishTask) SetLifecycleHooks(hooks outbound.LifecycleHooks) {
	u.hooks = hooks
}

// SetResultSync sets the sync that brings the result of a remote task back to the master. Nil, the default, syncs none.
func (u *FinishTask) SetResultSync(sync *NodeResultSync) {
	u.resultSync = sync
}

// SetProcessCloser sets the port that lists and closes the processes using the worktree files.
// Nil, the default, closes none.
func (u *FinishTask) SetProcessCloser(closer outbound.WorktreeProcessCloser) {
	u.closer = closer
}

// Execute finishes the task. It fails, changing nothing, when the task is missing, its status does not allow
// finishing, or a pre hook blocks it (the error wraps errors.ErrHookBlocked). A consolidation failure is returned
// after the task is rolled back. The finish is the task_finish action of v1: it has no merge, which is the
// separate MergeTask use case.
//
// Two finishes of one task never overlap: the second one is refused while the first is in flight, so the pre hooks
// run once. The claim is only in memory, which is enough for the single server process. A finish that ends in a
// blocked pre hook changes nothing, so it releases the claim with the status as it was.
func (u *FinishTask) Execute(ctx context.Context, id models.TaskID) error {
	_, err := u.ExecuteClosing(ctx, id, nil)
	return err
}

// FinishOutcome is what a finish that succeeded left behind. It is not an error: the task is awaiting review.
type FinishOutcome struct {
	// NotClosed are the selected processes that were still using the worktree after the attempt to close them. When
	// the check itself failed, every selected process is listed, because none could be confirmed closed.
	NotClosed []models.WorktreeProcess
	// CloseError is what the closer reported; it is set exactly when NotClosed is not empty.
	CloseError error
}

// Preview lists the processes that use the files of the worktree, so the user can decide which ones to close
// before the finish. It changes nothing: the status, the agent and the worktree stay as they are. A task that
// cannot finish is refused with the same error as Execute. A scan that fails is logged and answers what it found with
// an error wrapping werrors.ErrProcessScanIncomplete: the list may be partial, so the caller warns and still offers
// it, because the scan must never block the finish.
func (u *FinishTask) Preview(ctx context.Context, id models.TaskID) ([]models.WorktreeProcess, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	if !task.Status.CanFinish() {
		return nil, invalidState("finalizar", task.Status)
	}
	if u.closer == nil || task.WorktreePath == "" {
		return nil, nil
	}
	users, err := u.closer.ListUsers(ctx, id, task.WorktreePath)
	if err != nil {
		slog.Warn("could not list the processes using the worktree", "task_id", id.String(), "error", err)
		return users, fmt.Errorf("%w: %w", werrors.ErrProcessScanIncomplete, err)
	}
	return users, nil
}

// ExecuteClosing is Execute that also closes the selected processes, once the agent is stopped and before the
// commit. The selection comes from Preview; the closer re-checks each process before it acts.
//
// The error is the failure of the finish. A finish that succeeded but left selected processes running returns a nil
// error and reports them in the outcome, so no caller can mistake it for a failed finish.
func (u *FinishTask) ExecuteClosing(ctx context.Context, id models.TaskID, selected []models.WorktreeProcess) (FinishOutcome, error) {
	var outcome FinishOutcome
	err := u.run(ctx, id, selected, &outcome)
	return outcome, err
}

// run is the finish itself; it fills outcome when the finish succeeds.
func (u *FinishTask) run(ctx context.Context, id models.TaskID, selected []models.WorktreeProcess, outcome *FinishOutcome) error {
	if !u.begin(id) {
		task, err := u.lifecycle.Load(ctx, id)
		if err != nil {
			return err
		}
		return invalidState("finalizar", task.Status)
	}
	defer u.end(id)

	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return err
	}
	if !task.Status.CanFinish() {
		return invalidState("finalizar", task.Status)
	}
	// The status the task had when the finish started: a failed finish goes back to it (see rollback).
	previous := task.Status
	workspacePath, err := u.hookWorkspacePath(ctx, task)
	if err != nil {
		return err
	}
	// The pre hooks run before anything changes, so a block leaves the task as it was, and before the commit, so
	// the edits the hooks make are committed too.
	preReport, preErr := runLifecycleHooks(ctx, u.hooks, models.HookRequest{
		Event:         models.HookEventFinish,
		Phase:         models.HookPhasePre,
		Task:          task,
		WorkspacePath: workspacePath,
	})
	logHookWarnings(id, preReport)
	if preErr != nil {
		if !errors.Is(preErr, werrors.ErrHookBlocked) {
			preErr = fmt.Errorf("%w: %w", werrors.ErrHookBlocked, preErr)
		}
		return preErr
	}
	// From here the finish is detached from the request: a closed tab or an aborted htmx call must not leave the task
	// in finishing, because the status writes of a cancelled context would fail and nothing would ever leave it.
	detached := context.WithoutCancel(ctx)
	if err := u.lifecycle.Transition(detached, id, models.StatusFinishing, nil); err != nil {
		return err
	}
	agent, notClosed, err := u.consolidate(detached, task, selected)
	if err != nil {
		return u.rollback(detached, id, previous, agent, err)
	}
	// A remote task's result is pending from its commit on the node until the master holds the copy and the node has
	// cleaned up. The mark is written first, so a crash before the sync leaves the task pending for the retry.
	syncResult := u.resultSync != nil && task.IsRemote()
	if syncResult {
		if err := u.resultSync.MarkPending(detached, id); err != nil {
			// The mark write can fail after it landed, so the mark is cleared even though the write reported an error.
			u.unmarkResult(detached, id)
			return u.rollback(detached, id, previous, agent, err)
		}
	}
	if err := u.lifecycle.Transition(detached, id, models.StatusAwaitingReview, nil); err != nil {
		if syncResult {
			u.unmarkResult(detached, id)
		}
		return u.rollback(detached, id, previous, agent, err)
	}
	task.Status = models.StatusAwaitingReview
	// A sync that cannot complete (the node is offline, for example) does not fail the finish: the work is committed on
	// the node, the task stays pending and the retry completes the sync.
	if syncResult {
		if err := u.resultSync.Sync(detached, task); err != nil {
			slog.Warn("the node result stays pending until the node can be synced", "task_id", id.String(), "error", err)
		}
	}
	// The post hooks run once the task awaits review; their failure does not fail the finish.
	runPostLifecycleHooks(ctx, u.hooks, models.HookEventFinish, task, workspacePath)
	u.cleanup.CleanupTask(detached, id)
	// The finish is done; a process that stayed running is reported so the user is not left believing it was closed.
	*outcome = notClosed
	return nil
}

func (u *FinishTask) begin(id models.TaskID) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, busy := u.inFlight[id]; busy {
		return false
	}
	u.inFlight[id] = struct{}{}
	return true
}

func (u *FinishTask) end(id models.TaskID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.inFlight, id)
}

// hookWorkspacePath returns the folder of the task's workspace for the hooks. Without hooks it returns "" and makes
// no lookup, so the finish is unchanged when no hooks are set.
func (u *FinishTask) hookWorkspacePath(ctx context.Context, task models.Task) (string, error) {
	if u.hooks == nil {
		return "", nil
	}
	workspace, err := u.lifecycle.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		return "", err
	}
	return workspace.Path, nil
}

// agentLeft says what the consolidation left of the agent.
type agentLeft int

const (
	// agentAlive: a stop failed, so the agent is still alive.
	agentAlive agentLeft = iota
	// agentNotRunning: no agent was alive when the finish checked, for example it crashed.
	agentNotRunning
	// agentStopped: the finish stopped the live agent.
	agentStopped
)

// unmarkResult clears the pending mark a finish may have written before a step that failed. A failed mark write can
// still have landed, which is why the clear runs for it too. The task is rolled back out of review anyway, so a failed
// clear is only logged: the rollback is what the user sees. The rule that a task outside review awaits no sync is stated on
// models.Task.AwaitsResultSync.
func (u *FinishTask) unmarkResult(ctx context.Context, id models.TaskID) {
	if err := u.resultSync.Unmark(ctx, id); err != nil {
		slog.Warn("cannot clear the pending result of a finish that did not reach review", "task_id", id.String(), "error", err)
	}
}

// rollback returns a task that left finishing with a failure to the status it should have. The target is failed when
// the previous status was finishing (a finish that died halfway). It is interrupted when the finish stopped a live agent,
// and also when no agent was alive and the previous status claimed one: a running or idle status would be false then.
// Otherwise it is the previous status (a failed stop leaves the agent alive). The failure is the error text, so the task
// stays visible with the reason. errors.Join keeps errors.Is and errors.As working on the original error when the
// restore itself fails too.
func (u *FinishTask) rollback(ctx context.Context, id models.TaskID, previous models.TaskStatus, agent agentLeft, cause error) error {
	target := previous
	switch {
	case previous == models.StatusFinishing:
		target = models.StatusFailed
	case agent == agentStopped, agent == agentNotRunning && previous.HasLiveAgent():
		target = models.StatusInterrupted
	}
	message := cause.Error()
	if err := u.lifecycle.Transition(ctx, id, target, &message); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

// consolidate stops the agent when it is still alive and commits every pending change of the task. A multi-project task
// commits each of its repositories in its own worktree, in the order TaskRepos gives them; the first failure stops the
// consolidation, so the repositories after it are not committed. It reports what is left of the agent: a failed stop
// leaves it alive, so the previous status is kept as it was. The outcome is not a failure of the consolidation: it
// tells which selected processes could not be closed, and the commit still runs.
func (u *FinishTask) consolidate(ctx context.Context, task models.Task, selected []models.WorktreeProcess) (agentLeft, FinishOutcome, error) {
	agent := agentNotRunning
	if u.runtime.IsRunning(ctx, task.ID) {
		if err := u.runtime.Stop(ctx, task.ID); err != nil {
			return agentAlive, FinishOutcome{}, err
		}
		agent = agentStopped
	}
	notClosed := u.closeWorktreeUsers(ctx, task, selected)
	repos, _, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return agent, FinishOutcome{}, err
	}
	message := resultCommitMessage(task)
	// The commits run on the node of the task: this PC for a local task (no node in the context), its node otherwise.
	commitCtx := outbound.WithWorktreeNode(ctx, task.NodeID)
	for _, repo := range repos {
		if _, err := u.worktrees.CommitAll(commitCtx, repo.WorktreePath, message); err != nil {
			return agent, FinishOutcome{}, err
		}
	}
	return agent, notClosed, nil
}

// closeWorktreeUsers closes the processes the user selected (terminals, dev servers, children the agent left
// behind), so nothing keeps writing while the commit is made and nothing holds the files afterwards. It never fails
// the finish: a failure is logged and the processes still using the worktree are returned for the caller to report.
func (u *FinishTask) closeWorktreeUsers(ctx context.Context, task models.Task, selected []models.WorktreeProcess) FinishOutcome {
	if u.closer == nil || task.WorktreePath == "" || len(selected) == 0 {
		return FinishOutcome{}
	}
	closed, err := u.closer.CloseUsers(ctx, task.WorktreePath, selected)
	if closed > 0 {
		slog.Info("closed the processes using the worktree", "task_id", task.ID.String(), "count", closed)
	}
	if err == nil {
		return FinishOutcome{}
	}
	slog.Warn("could not close every selected process", "task_id", task.ID.String(), "error", err)
	left := u.stillRunning(ctx, task, selected)
	if len(left) == 0 {
		// The closer reported a failure but every selected process is gone: nothing to tell the user.
		return FinishOutcome{}
	}
	return FinishOutcome{NotClosed: left, CloseError: err}
}

// stillRunning narrows the selection to the processes that still use the worktree, by pid and start token, so the
// notice names only those. When the check cannot run, nothing is confirmed closed and the whole selection is kept.
func (u *FinishTask) stillRunning(ctx context.Context, task models.Task, selected []models.WorktreeProcess) []models.WorktreeProcess {
	current, err := u.closer.ListUsers(ctx, task.ID, task.WorktreePath)
	if err != nil {
		slog.Warn("could not check which selected processes are still running", "task_id", task.ID.String(), "error", err)
		return selected
	}
	type identity struct {
		pid     int
		started string
	}
	alive := make(map[identity]struct{}, len(current))
	for _, item := range current {
		alive[identity{item.PID, item.Started}] = struct{}{}
	}
	left := make([]models.WorktreeProcess, 0, len(selected))
	for _, item := range selected {
		if _, ok := alive[identity{item.PID, item.Started}]; ok {
			left = append(left, item)
		}
	}
	return left
}
