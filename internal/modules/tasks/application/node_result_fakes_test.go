package application_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// syncTrace records the order of the steps of a sync across the node and the master: "commit", "fetch" and "remove".
type syncTrace struct {
	mu    sync.Mutex
	steps []string
}

// add records one step; a nil trace records nothing, so the fakes work without one.
func (t *syncTrace) add(step string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.steps = append(t.steps, step)
}

// fakeNodeResults is the master side of the node result sync: FetchBranch returns head, or fetchErr when set, and
// records each call as "node|repo|path|branch|ref". A successful fetch leaves the copy held, as the master does. The
// sync tests run it concurrently, so every field it writes is guarded by mu.
type fakeNodeResults struct {
	outbound.NodeResults
	mu       sync.Mutex
	head     string
	fetchErr error
	fetched  []string
	// onFetch, when set, runs inside FetchBranch after the call is recorded and before it answers. A test uses it to
	// interleave another step between the listing and the removal.
	onFetch func()
	// held lists the result refs the master already holds; heldErr fails HasResult.
	held    []string
	heldErr error
	// released records "repo|ref" for each ReleaseResult call.
	released []string
	// listed maps a repository to the result refs it holds, for ListResults; listErrs fails the listing of a repository.
	listed   map[string][]string
	listErrs map[string]error
	// resultHead is the commit ResultHead answers for a held ref; trace records the steps of a sync.
	resultHead string
	trace      *syncTrace
	// releaseErrs fails the first ReleaseResult of a repository, and is then cleared, so a retry succeeds. absent lists the
	// repositories that do not hold the result, whatever ref is asked.
	releaseErrs map[string]error
	absent      map[string]bool
}

// ResultHead answers the head of a held ref, and an error for a ref the master does not hold.
func (f *fakeNodeResults) ResultHead(_ context.Context, _ string, ref string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, held := range f.held {
		if held == ref {
			return f.resultHead, nil
		}
	}
	return "", fmt.Errorf("la copia %s no existe", ref)
}

// ListResults answers the refs the repository holds, or the listing error of that repository.
func (f *fakeNodeResults) ListResults(_ context.Context, repoPath string) ([]string, error) {
	if err := f.listErrs[repoPath]; err != nil {
		return nil, err
	}
	return append([]string(nil), f.listed[repoPath]...), nil
}

func (f *fakeNodeResults) ReleaseResult(_ context.Context, repoPath string, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.releaseErrs[repoPath]; err != nil {
		delete(f.releaseErrs, repoPath)
		return err
	}
	f.released = append(f.released, repoPath+"|"+ref)
	// A released copy is no longer held, as the master repository does after the delete.
	for i, held := range f.held {
		if held == ref {
			f.held = append(f.held[:i], f.held[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeNodeResults) HasResult(_ context.Context, repoPath string, ref string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.heldErr != nil {
		return false, f.heldErr
	}
	if f.absent[repoPath] {
		return false, nil
	}
	for _, held := range f.held {
		if held == ref {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeNodeResults) FetchBranch(_ context.Context, nodeID string, repoPath string, worktreePath string, branch string, ref string) (string, error) {
	f.mu.Lock()
	f.fetched = append(f.fetched, nodeID+"|"+repoPath+"|"+worktreePath+"|"+branch+"|"+ref)
	hook := f.onFetch
	f.mu.Unlock()
	f.trace.add("fetch")
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fetchErr != nil {
		return "", f.fetchErr
	}
	f.held = append(f.held, ref)
	return f.head, nil
}

// fakeNodeWorktree is the worktree host of one node. It records the node each call ran on, and the head a removal was
// confirmed with. exists answers Exists until a Remove takes the worktree away; existsErr fails Exists and removeErr
// fails Remove.
type fakeNodeWorktree struct {
	outbound.Worktree
	mu        sync.Mutex
	exists    bool
	existsErr error
	removeErr error
	// pending is the uncommitted work of the node worktree. CommitAll commits it and returns true, and nothing is
	// committed (false) when nothing is pending; Remove refuses a worktree that holds pending work, as the node does
	// (worktree_dirty, not ready). commitErr fails CommitAll.
	pending   bool
	commitErr error
	trace     *syncTrace
	commits   []string
	// commitMsgs records the message of each CommitAll call.
	commitMsgs []string
	checked    []string
	removals   []string
}

func (w *fakeNodeWorktree) CommitAll(ctx context.Context, path string, message string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.commits = append(w.commits, outbound.WorktreeNodeOf(ctx)+"|"+path)
	w.commitMsgs = append(w.commitMsgs, message)
	w.trace.add("commit")
	if w.commitErr != nil {
		return false, w.commitErr
	}
	committed := w.pending
	w.pending = false
	return committed, nil
}

func (w *fakeNodeWorktree) Exists(ctx context.Context, path string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.checked = append(w.checked, outbound.WorktreeNodeOf(ctx)+"|"+path)
	return w.exists, w.existsErr
}

func (w *fakeNodeWorktree) Remove(ctx context.Context, _ string, path string, branch string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.removeErr != nil {
		return w.removeErr
	}
	if w.pending {
		return fmt.Errorf("%w: el nodo tiene cambios sin confirmar (worktree_dirty)", werrors.ErrNodeNotReady)
	}
	w.trace.add("remove")
	w.removals = append(w.removals, outbound.WorktreeNodeOf(ctx)+"|"+path+"|"+branch+"|"+outbound.ConfirmedHeadOf(ctx))
	w.exists = false
	return nil
}

// fakeResultState keeps the pending-sync state of the tasks in memory. pending is what ListResultPending lists (the
// tasks given to track); since holds the mark of each pending task, which the task row carries in the persistence.
// listErr fails ListResultPending; markErr fails MarkResultPending after the mark is recorded, as a write whose reply
// failed after it landed. Every field is guarded by mu.
type fakeResultState struct {
	mu      sync.Mutex
	pending map[models.TaskID]models.Task
	since   map[models.TaskID]time.Time
	marked  []models.TaskID
	cleared []models.TaskID
	listErr error
	markErr error
}

// newFakeResultState starts with every given task pending, marked at the fixed clock.
func newFakeResultState(tasks ...models.Task) *fakeResultState {
	state := &fakeResultState{pending: make(map[models.TaskID]models.Task), since: make(map[models.TaskID]time.Time)}
	for _, task := range tasks {
		state.track(task)
	}
	return state
}

// track makes task pending, with its mark set at the fixed clock.
func (s *fakeResultState) track(task models.Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[task.ID] = task
	s.since[task.ID] = clock()
}

// markedSince returns the mark of the task, or nil when nothing is pending for it.
func (s *fakeResultState) markedSince(id models.TaskID) *time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.since[id]
	if !ok {
		return nil
	}
	return &at
}

func (s *fakeResultState) MarkResultPending(_ context.Context, id models.TaskID, since time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.marked = append(s.marked, id)
	if _, ok := s.since[id]; !ok {
		s.since[id] = since
	}
	return s.markErr
}

func (s *fakeResultState) ClearResultPending(_ context.Context, id models.TaskID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleared = append(s.cleared, id)
	delete(s.pending, id)
	delete(s.since, id)
	return nil
}

// ListResultPending lists the pending tasks, each carrying its mark, as the persistence does.
func (s *fakeResultState) ListResultPending(_ context.Context) ([]models.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	tasks := make([]models.Task, 0, len(s.pending))
	for id, task := range s.pending {
		if at, ok := s.since[id]; ok {
			task.ResultPendingSince = &at
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

// syncRepo is the task table of the sync tests. The pending mark is a column of the task row, so a read reports the mark
// the state keeps, as the persistence does.
type syncRepo struct {
	*fakeRepository
	state *fakeResultState
}

func (r syncRepo) Find(ctx context.Context, id models.TaskID) (*models.Task, error) {
	found, err := r.fakeRepository.Find(ctx, id)
	if err != nil || found == nil {
		return found, err
	}
	found.ResultPendingSince = r.state.markedSince(id)
	return found, nil
}
