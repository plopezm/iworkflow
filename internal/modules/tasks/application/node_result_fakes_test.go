package application_test

import (
	"context"
	"time"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeResults is the master side of the node result sync: FetchBranch returns head, or fetchErr when set, and
// records each call as "node|repo|path|branch|ref".
type fakeNodeResults struct {
	outbound.NodeResults
	head     string
	fetchErr error
	fetched  []string
	// held lists the result refs the master already holds; heldErr fails HasResult.
	held    []string
	heldErr error
	// released records "repo|ref" for each ReleaseResult call.
	released []string
	// listed maps a repository to the result refs it holds, for ListResults; listErrs fails the listing of a repository.
	listed   map[string][]string
	listErrs map[string]error
}

// ListResults answers the refs the repository holds, or the listing error of that repository.
func (f *fakeNodeResults) ListResults(_ context.Context, repoPath string) ([]string, error) {
	if err := f.listErrs[repoPath]; err != nil {
		return nil, err
	}
	return append([]string(nil), f.listed[repoPath]...), nil
}

func (f *fakeNodeResults) ReleaseResult(_ context.Context, repoPath string, ref string) error {
	f.released = append(f.released, repoPath+"|"+ref)
	return nil
}

func (f *fakeNodeResults) HasResult(_ context.Context, _ string, ref string) (bool, error) {
	if f.heldErr != nil {
		return false, f.heldErr
	}
	for _, held := range f.held {
		if held == ref {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeNodeResults) FetchBranch(_ context.Context, nodeID string, repoPath string, worktreePath string, branch string, ref string) (string, error) {
	f.fetched = append(f.fetched, nodeID+"|"+repoPath+"|"+worktreePath+"|"+branch+"|"+ref)
	if f.fetchErr != nil {
		return "", f.fetchErr
	}
	return f.head, nil
}

// fakeNodeWorktree is the worktree host of one node. It records the node each call ran on, and the head a removal was
// confirmed with. exists answers Exists, existsErr fails it and removeErr fails Remove.
type fakeNodeWorktree struct {
	outbound.Worktree
	exists    bool
	existsErr error
	removeErr error
	commits   []string
	checked   []string
	removals  []string
}

func (w *fakeNodeWorktree) CommitAll(ctx context.Context, path string, _ string) (bool, error) {
	w.commits = append(w.commits, outbound.WorktreeNodeOf(ctx)+"|"+path)
	return true, nil
}

func (w *fakeNodeWorktree) Exists(ctx context.Context, path string) (bool, error) {
	w.checked = append(w.checked, outbound.WorktreeNodeOf(ctx)+"|"+path)
	return w.exists, w.existsErr
}

func (w *fakeNodeWorktree) Remove(ctx context.Context, _ string, path string, branch string) error {
	if w.removeErr != nil {
		return w.removeErr
	}
	w.removals = append(w.removals, outbound.WorktreeNodeOf(ctx)+"|"+path+"|"+branch+"|"+outbound.ConfirmedHeadOf(ctx))
	return nil
}

// fakeResultState keeps the pending-sync state of the tasks in memory. listErr fails ListResultPending.
type fakeResultState struct {
	pending map[models.TaskID]models.Task
	marked  []models.TaskID
	cleared []models.TaskID
	listErr error
}

func newFakeResultState(tasks ...models.Task) *fakeResultState {
	state := &fakeResultState{pending: make(map[models.TaskID]models.Task)}
	for _, task := range tasks {
		state.pending[task.ID] = task
	}
	return state
}

func (s *fakeResultState) MarkResultPending(_ context.Context, id models.TaskID, _ time.Time) error {
	s.marked = append(s.marked, id)
	return nil
}

func (s *fakeResultState) ClearResultPending(_ context.Context, id models.TaskID) error {
	s.cleared = append(s.cleared, id)
	delete(s.pending, id)
	return nil
}

func (s *fakeResultState) ListResultPending(_ context.Context) ([]models.Task, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	tasks := make([]models.Task, 0, len(s.pending))
	for _, task := range s.pending {
		tasks = append(tasks, task)
	}
	return tasks, nil
}
