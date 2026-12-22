//nolint:wrapcheck // Port errors are returned unwrapped: the node's refusal text is the one the user sees.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// resultRefNamespace is the prefix of the master copies of the node results (outbound.NodeResultRef).
const resultRefNamespace string = "refs/relay/"

// staleLookupStopAfter is how many task lookups in a row must fail before a release sweep stops. One failing row is skipped;
// that many in a row is a store that is down, and the sweep stops so it does not ask the store once per copy.
const staleLookupStopAfter = 3

// errResultNotHeld means a node worktree is gone and the master holds no copy of its result.
var errResultNotHeld = errors.New("el resultado no está en este PC")

// NodeResultSync brings the work of a finished node task back to the master (S10). The master takes the task branch
// into refs/relay/<node>/<task> of its own repository, and only then the node removes its worktree, confirmed at the
// head the master holds. A task whose sync does not complete stays pending, and the sweep retries it. Every step is
// idempotent, so a retry after any failure is safe. The turn of a task is the lifecycle's (taskTurns), shared with the
// resume, so a sync never interleaves with the steps that make the worktree live again.
type NodeResultSync struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
	results   outbound.NodeResults
	state     outbound.ResultSyncState
	now       func() time.Time
}

// NewNodeResultSync builds the sync on its ports. now is the injected clock that stamps the pending state.
func NewNodeResultSync(lifecycle *TaskLifecycle, worktrees outbound.Worktree, results outbound.NodeResults, state outbound.ResultSyncState, now func() time.Time) *NodeResultSync {
	return &NodeResultSync{lifecycle: lifecycle, worktrees: worktrees, results: results, state: state, now: now}
}

// resultCommitMessage is the message of the commit that puts the pending work of a task on its node branch. The finish and
// the sync write the same one, so the commit is the same whichever runs it.
func resultCommitMessage(task models.Task) string {
	return "pi: " + task.Title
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
// The steps of one task run one at a time (the lifecycle's turn). Per repository, a live worktree is first committed on the
// node, so the branch holds the work the node has, then copied to the master, and then removed at the head the master holds.
// The task is read before each step that touches the node, because the user may have resumed it since the listing: a task
// that no longer awaits its sync keeps its worktree.
func (u *NodeResultSync) sync(ctx context.Context, task models.Task) (bool, error) {
	ref, err := outbound.NodeResultRef(task.NodeID, task.ID.String())
	if err != nil {
		return false, err
	}
	release, err := u.lifecycle.turns.acquire(ctx, task.ID)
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
		awaiting, err := u.awaitsSync(ctx, task.ID)
		if err != nil {
			return false, err
		}
		if !awaiting {
			slog.Info("the node worktree is kept: the task left review", "task_id", task.ID.String(), "worktree", repo.WorktreePath)
			return false, nil
		}
		// The pending work of the node is committed first, as the finish does. A commit with nothing pending is empty and
		// not an error; a failed commit keeps the task pending, and nothing below runs.
		if _, err := u.worktrees.CommitAll(nodeCtx, repo.WorktreePath, resultCommitMessage(task)); err != nil {
			return false, err
		}
		head, err := u.fetchHead(ctx, task, repo, ref)
		if err != nil {
			return false, err
		}
		awaiting, err = u.awaitsSync(ctx, task.ID)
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

// fetchHead copies the branch of the repository from its node into the master as ref, and returns the head it copied. When the
// node no longer has the branch, the master's own copy is the head: the node then confirms its worktree against that commit
// before it removes it, so the copy is used only when the worktree still is that commit. Without a copy the branch cannot be
// confirmed, and the error stays.
func (u *NodeResultSync) fetchHead(ctx context.Context, task models.Task, repo TaskRepo, ref string) (string, error) {
	head, err := u.results.FetchBranch(ctx, task.NodeID, repo.RepoPath, repo.WorktreePath, task.Branch, ref)
	if err == nil {
		return head, nil
	}
	if !errors.Is(err, outbound.ErrNodeBranchGone) {
		return "", err
	}
	held, herr := u.results.HasResult(ctx, repo.RepoPath, ref)
	if herr != nil {
		return "", herr
	}
	if !held {
		return "", err
	}
	slog.Info("the node no longer has the task branch: its worktree is confirmed at the master copy", "task_id", task.ID.String(), "worktree", repo.WorktreePath)
	return u.results.ResultHead(ctx, repo.RepoPath, ref)
}

// awaitsSync reads the task as it is now, so a status the user set since the listing is seen before a removal.
func (u *NodeResultSync) awaitsSync(ctx context.Context, id models.TaskID) (bool, error) {
	current, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return false, err
	}
	return current.AwaitsResultSync(), nil
}

// Execute retries every pending result and returns how many were synced, then releases the master copies that a release
// left behind (ReleaseStale). A task is synced only while it awaits its sync (models.Task.AwaitsResultSync): a task that moved
// on may be running again in its node worktree, and that worktree must not be removed under it. The sweep goes on past a
// failure and reports every failure it met, joined. It does not log them: the caller logs each distinct cause once, so a
// failure that persists is not repeated on every pass.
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
// repository that cannot be listed does not stop the others; its failure is returned with the others, joined. A failed task
// lookup skips that copy and the pass goes on, so one bad row never blocks the copies after it. Only staleLookupStopAfter
// failed lookups in a row end the pass (a store-wide outage), and the next pass retries. Every task is looked up once per
// pass. Every step is idempotent: a copy that is already gone is simply
// not listed. It returns how many copies it released.
func (u *NodeResultSync) ReleaseStale(ctx context.Context) (int, error) {
	workspaces, err := u.lifecycle.Workspaces(ctx)
	if err != nil {
		return 0, fmt.Errorf("listar los espacios de trabajo: %w", err)
	}
	released := 0
	var failures []error
	// failedInARow counts the failed lookups since the last good one, across the repositories: a store-wide outage crosses them.
	failedInARow := 0
	lookup := newStaleLookup(u.lifecycle.Repository())
	for _, workspace := range workspaces {
		refs, err := u.results.ListResults(ctx, workspace.Path)
		if err != nil {
			failures = append(failures, fmt.Errorf("listar las copias de %s: %w", workspace.Path, err))
			continue
		}
		for _, ref := range refs {
			stale, err := u.isStaleResult(ctx, ref, lookup)
			if err != nil {
				failures = append(failures, fmt.Errorf("revisar la copia %s: %w", ref, err))
				failedInARow++
				if failedInARow == staleLookupStopAfter {
					return released, errors.Join(failures...)
				}
				continue
			}
			failedInARow = 0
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

// staleLookup reads each task of one sweep pass once: the copies of a task can sit in several repositories.
type staleLookup struct {
	repo  outbound.TaskRepository
	tasks map[models.TaskID]*models.Task
}

func newStaleLookup(repo outbound.TaskRepository) *staleLookup {
	return &staleLookup{repo: repo, tasks: map[models.TaskID]*models.Task{}}
}

// find returns the task, nil when it does not exist, and remembers the answer for the rest of the pass.
func (l *staleLookup) find(ctx context.Context, id models.TaskID) (*models.Task, error) {
	if found, ok := l.tasks[id]; ok {
		return found, nil
	}
	found, err := l.repo.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	l.tasks[id] = found
	return found, nil
}

// isStaleResult reports whether ref is the master copy of a task of this node that no longer needs it: the task is merged or
// discarded, or it no longer exists. A ref this sweep does not own is never stale, so it is never released.
func (u *NodeResultSync) isStaleResult(ctx context.Context, ref string, lookup *staleLookup) (bool, error) {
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
	found, err := lookup.find(ctx, id)
	if err != nil {
		return false, err
	}
	if found == nil {
		return true, nil
	}
	return found.NodeID == node && found.Status.IsClosed(), nil
}
