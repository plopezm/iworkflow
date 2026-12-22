//nolint:wrapcheck // Port errors are returned unwrapped: the node's refusal text is the one the user sees.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// resultRefNamespace is the prefix of the master copies of the node results (outbound.NodeResultRef).
const resultRefNamespace string = "refs/relay/"

// errResultNotHeld means a node worktree is gone and the master holds no copy of its result.
var errResultNotHeld = errors.New("el resultado no está en este PC")

// NodeResultSync brings the work of a finished node task back to the master (S10). The master takes the task branch
// into refs/relay/<node>/<task> of its own repository, and only then the node removes its worktree, confirmed at the
// head the master holds. A task whose sync does not complete stays pending, and the sweep retries it. Every step is
// idempotent, so a retry after any failure is safe.
type NodeResultSync struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
	results   outbound.NodeResults
	state     outbound.ResultSyncState
	now       func() time.Time
	// mu guards slots. The finish of a task and the sweep may sync it at the same time.
	mu    sync.Mutex
	slots map[models.TaskID]*syncSlot
}

// syncSlot is the turn of one task: the channel holds a token while a sync of the task runs. users counts the syncs that
// hold or wait for the token, and the slot is dropped when the last of them leaves.
type syncSlot struct {
	turn  chan struct{}
	users int
}

// NewNodeResultSync builds the sync on its ports. now is the injected clock that stamps the pending state.
func NewNodeResultSync(lifecycle *TaskLifecycle, worktrees outbound.Worktree, results outbound.NodeResults, state outbound.ResultSyncState, now func() time.Time) *NodeResultSync {
	return &NodeResultSync{lifecycle: lifecycle, worktrees: worktrees, results: results, state: state, now: now, slots: make(map[models.TaskID]*syncSlot)}
}

// MarkPending records that the result of the task awaits its sync. The finish calls it once the work is committed on
// the node and before the sync is attempted, so a crash in between leaves the task pending.
func (u *NodeResultSync) MarkPending(ctx context.Context, id models.TaskID) error {
	return u.state.MarkResultPending(ctx, id, u.now())
}

// Unmark clears the pending mark of a task whose finish did not reach review, so no pending state outlives the finish that
// wrote it.
func (u *NodeResultSync) Unmark(ctx context.Context, id models.TaskID) error {
	return u.state.ClearResultPending(ctx, id)
}

// Sync copies the branch of each repository of the task from its node into the master, then removes the node worktree
// of that repository at the head the master confirmed. A repository whose node worktree is already gone was removed by
// an earlier sync, so it is skipped. On success the task is cleared from the pending state; on any failure it stays
// pending and the node keeps what it has not yet released. A task that no longer awaits its sync (AwaitsResultSync) at
// the removal is left alone: see sync.
func (u *NodeResultSync) Sync(ctx context.Context, task models.Task) error {
	_, err := u.sync(ctx, task)
	return err
}

// sync is Sync, and it also reports whether the task was synced. It is false when the task was left alone because it no
// longer awaits its sync, which is not a failure.
//
// The syncs of one task run one at a time: a sync that starts while another one of the task runs waits for it, and then
// finds the worktree gone and the copy held, so the fetch and the removal run once. The task is read again right before each
// removal, because the user may have resumed it since the listing: a task that no longer awaits its sync keeps its worktree.
func (u *NodeResultSync) sync(ctx context.Context, task models.Task) (bool, error) {
	ref, err := outbound.NodeResultRef(task.NodeID, task.ID.String())
	if err != nil {
		return false, err
	}
	release, err := u.acquire(ctx, task.ID)
	if err != nil {
		return false, err
	}
	defer release()
	repos, _, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return false, err
	}
	nodeCtx := outbound.WithWorktreeNode(ctx, task.NodeID)
	for _, repo := range repos {
		exists, err := u.worktrees.Exists(nodeCtx, repo.WorktreePath)
		if err != nil {
			return false, err
		}
		if !exists {
			// An earlier sync removed the worktree, and it only does so once the master holds the copy. A worktree gone
			// without that copy lost its work on the node: the task stays pending and nothing is cleared.
			held, err := u.results.HasResult(ctx, repo.RepoPath, ref)
			if err != nil {
				return false, err
			}
			if !held {
				return false, fmt.Errorf("el nodo no tiene el worktree %s y este PC no tiene su copia: %w", repo.WorktreePath, errResultNotHeld)
			}
			continue
		}
		head, err := u.results.FetchBranch(ctx, task.NodeID, repo.RepoPath, repo.WorktreePath, task.Branch, ref)
		if err != nil {
			return false, err
		}
		awaiting, err := u.awaitsSync(ctx, task.ID)
		if err != nil {
			return false, err
		}
		if !awaiting {
			slog.Info("the node worktree is kept: the task left review", "task_id", task.ID.String(), "worktree", repo.WorktreePath)
			return false, nil
		}
		if err := u.worktrees.Remove(outbound.WithConfirmedHead(nodeCtx, head), repo.RepoPath, repo.WorktreePath, task.Branch); err != nil {
			return false, err
		}
	}
	return true, u.state.ClearResultPending(ctx, task.ID)
}

// awaitsSync reads the task as it is now, so a status the user set since the listing is seen before a removal.
func (u *NodeResultSync) awaitsSync(ctx context.Context, id models.TaskID) (bool, error) {
	current, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return false, err
	}
	return current.AwaitsResultSync(), nil
}

// acquire takes the turn of the task, waiting for the syncs of it that run. It gives up when ctx ends first.
func (u *NodeResultSync) acquire(ctx context.Context, id models.TaskID) (func(), error) {
	u.mu.Lock()
	slot := u.slots[id]
	if slot == nil {
		slot = &syncSlot{turn: make(chan struct{}, 1)}
		u.slots[id] = slot
	}
	slot.users++
	u.mu.Unlock()
	select {
	case slot.turn <- struct{}{}:
		return func() {
			<-slot.turn
			u.leave(id, slot)
		}, nil
	case <-ctx.Done():
		u.leave(id, slot)
		return nil, ctx.Err()
	}
}

// leave records that one sync of the task is done with its slot, and drops the slot when no sync of the task is left.
func (u *NodeResultSync) leave(id models.TaskID, slot *syncSlot) {
	u.mu.Lock()
	defer u.mu.Unlock()
	slot.users--
	if slot.users == 0 {
		delete(u.slots, id)
	}
}

// Execute retries every pending result and returns how many were synced, then releases the master copies that a release
// left behind (ReleaseStale). A task is synced only while it awaits its sync (models.Task.AwaitsResultSync): a task that moved
// on may be running again in its node worktree, and that worktree must not be removed under it. The sweep goes on past a
// failure and reports every failure it met, joined.
func (u *NodeResultSync) Execute(ctx context.Context) (int, error) {
	synced := 0
	var failures []error
	pending, err := u.state.ListResultPending(ctx)
	if err != nil {
		failures = append(failures, fmt.Errorf("listar los resultados pendientes: %w", err))
	}
	for _, task := range pending {
		if !task.AwaitsResultSync() {
			slog.Debug("pending node result skipped: the task left review", "task_id", task.ID.String(), "status", task.Status)
			continue
		}
		done, err := u.sync(ctx, task)
		if err != nil {
			slog.Warn("the node result is still pending", "task_id", task.ID.String(), "error", err)
			failures = append(failures, fmt.Errorf("tarea %s: %w", task.ID.String(), err))
			continue
		}
		if done {
			synced++
		}
	}
	if _, err := u.ReleaseStale(ctx); err != nil {
		failures = append(failures, err)
	}
	return synced, errors.Join(failures...)
}

// ReleaseStale deletes the master copies of the results of the merged or discarded tasks that a release did not reach: a
// release that failed after the merge or the discard left its ref behind, and nothing else asks for it again. A copy whose
// task is still open is kept, and so is a ref outside this sweep's namespace (another branch, a malformed name, or the copy of
// a task of another node). A copy whose task no longer exists is released. Each repository is listed on its own, so a
// repository that cannot be listed does not stop the others; its failure is returned with the others, joined. Every step is
// idempotent: a copy that is already gone is simply not listed. It returns how many copies it released.
func (u *NodeResultSync) ReleaseStale(ctx context.Context) (int, error) {
	workspaces, err := u.lifecycle.Workspaces(ctx)
	if err != nil {
		return 0, fmt.Errorf("listar los espacios de trabajo: %w", err)
	}
	released := 0
	var failures []error
	for _, workspace := range workspaces {
		refs, err := u.results.ListResults(ctx, workspace.Path)
		if err != nil {
			failures = append(failures, fmt.Errorf("listar las copias de %s: %w", workspace.Path, err))
			continue
		}
		for _, ref := range refs {
			stale, err := u.isStaleResult(ctx, ref)
			if err != nil {
				failures = append(failures, fmt.Errorf("revisar la copia %s: %w", ref, err))
				continue
			}
			if !stale {
				continue
			}
			if err := u.results.ReleaseResult(ctx, workspace.Path, ref); err != nil {
				failures = append(failures, fmt.Errorf("liberar la copia %s de %s: %w", ref, workspace.Path, err))
				continue
			}
			slog.Info("released a node result left behind by a finished task", "ref", ref, "repo", workspace.Path)
			released++
		}
	}
	return released, errors.Join(failures...)
}

// isStaleResult reports whether ref is the master copy of a task of this node that no longer needs it: the task is merged or
// discarded, or it no longer exists. A ref this sweep does not own is never stale, so it is never released.
func (u *NodeResultSync) isStaleResult(ctx context.Context, ref string) (bool, error) {
	inside, ok := strings.CutPrefix(ref, resultRefNamespace)
	if !ok {
		return false, nil
	}
	node, rest, ok := strings.Cut(inside, "/")
	if !ok {
		return false, nil
	}
	owned, err := outbound.NodeResultRef(node, rest)
	if err != nil || owned != ref {
		return false, nil
	}
	id, err := models.ParseTaskID(rest)
	if err != nil {
		return false, nil
	}
	found, err := u.lifecycle.Repository().Find(ctx, id)
	if err != nil {
		return false, err
	}
	if found == nil {
		return true, nil
	}
	return found.NodeID == node && found.Status.IsClosed(), nil
}
