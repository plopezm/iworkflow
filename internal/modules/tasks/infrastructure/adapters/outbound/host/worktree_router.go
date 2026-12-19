// Package host routes the git operations of the tasks to the host that runs them: this PC by default, or the
// irelay node the task runs on when the call carries one (see outbound.WithWorktreeNode).
//
//nolint:wrapcheck // The router passes the errors of the host it routes to unchanged: their text is user-visible, as in the local adapter.
package host

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// WorktreeRouter is an outbound.Worktree that runs each call on the host of its node. A call without a node runs on
// this PC, exactly as the local adapter does; a call with a node runs on that node's host, or fails with
// werrors.ErrNodeNotReady when the node cannot be reached.
type WorktreeRouter struct {
	local  outbound.Worktree
	remote outbound.RemoteWorktrees
}

var _ outbound.Worktree = (*WorktreeRouter)(nil)

// NewWorktreeRouter builds the router over the local worktree and the remote hosts of the irelay nodes.
func NewWorktreeRouter(local outbound.Worktree, remote outbound.RemoteWorktrees) *WorktreeRouter {
	return &WorktreeRouter{local: local, remote: remote}
}

// hostOf returns the worktree that runs a call: the one of the node carried by ctx, or this PC without a node.
func (r *WorktreeRouter) hostOf(ctx context.Context) (outbound.Worktree, error) {
	nodeID := outbound.WorktreeNodeOf(ctx)
	if nodeID == "" {
		return r.local, nil
	}
	return outbound.ResolveNodeWorktree(r.remote, nodeID)
}

// WorktreePath computes a path on this PC; it never touches a node.
func (r *WorktreeRouter) WorktreePath(workspaceName string, dirName string) string {
	return r.local.WorktreePath(workspaceName, dirName)
}

// ListBranches runs on the host of the node carried by ctx.
func (r *WorktreeRouter) ListBranches(ctx context.Context, repo string) ([]models.BranchOption, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return nil, err
	}
	return host.ListBranches(ctx, repo)
}

// RefreshRemotes runs on the host of the node carried by ctx.
func (r *WorktreeRouter) RefreshRemotes(ctx context.Context, repo string) error {
	host, err := r.hostOf(ctx)
	if err != nil {
		return err
	}
	return host.RefreshRemotes(ctx, repo)
}

// BranchExists runs on the host of the node carried by ctx.
func (r *WorktreeRouter) BranchExists(ctx context.Context, repo string, branch string) (bool, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return false, err
	}
	return host.BranchExists(ctx, repo, branch)
}

// Create runs on the host of the node carried by ctx.
func (r *WorktreeRouter) Create(ctx context.Context, repo string, baseBranch string, branch string, path string) error {
	host, err := r.hostOf(ctx)
	if err != nil {
		return err
	}
	return host.Create(ctx, repo, baseBranch, branch, path)
}

// CommitAll runs on the host of the node carried by ctx.
func (r *WorktreeRouter) CommitAll(ctx context.Context, path string, message string) (bool, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return false, err
	}
	return host.CommitAll(ctx, path, message)
}

// Diff runs on the host of the node carried by ctx.
func (r *WorktreeRouter) Diff(ctx context.Context, repo string, baseBranch string, branch string) (models.TaskDiff, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.TaskDiff{}, err
	}
	return host.Diff(ctx, repo, baseBranch, branch)
}

// DiffLive runs on the host of the node carried by ctx.
func (r *WorktreeRouter) DiffLive(ctx context.Context, worktree string, baseBranch string) (models.TaskDiff, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.TaskDiff{}, err
	}
	return host.DiffLive(ctx, worktree, baseBranch)
}

// DiffCommitted runs on the host of the node carried by ctx.
func (r *WorktreeRouter) DiffCommitted(ctx context.Context, worktree string, baseBranch string) (models.TaskDiff, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.TaskDiff{}, err
	}
	return host.DiffCommitted(ctx, worktree, baseBranch)
}

// DiffFingerprint runs on the host of the node carried by ctx.
func (r *WorktreeRouter) DiffFingerprint(ctx context.Context, repo string, baseBranch string, branch string) (string, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return "", err
	}
	return host.DiffFingerprint(ctx, repo, baseBranch, branch)
}

// PinRange runs on the host of the node carried by ctx.
func (r *WorktreeRouter) PinRange(ctx context.Context, repo string, baseBranch string, branch string, pinRef string) (models.DiffRange, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.DiffRange{}, err
	}
	return host.PinRange(ctx, repo, baseBranch, branch, pinRef)
}

// DiffRange runs on the host of the node carried by ctx.
func (r *WorktreeRouter) DiffRange(ctx context.Context, repo string, diffRange models.DiffRange) (models.TaskDiff, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.TaskDiff{}, err
	}
	return host.DiffRange(ctx, repo, diffRange)
}

// Merge runs on the host of the node carried by ctx.
func (r *WorktreeRouter) Merge(ctx context.Context, repo string, baseBranch string, branch string, message string) (models.MergeOutcome, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	return host.Merge(ctx, repo, baseBranch, branch, message)
}

// DirtyTree runs on the host of the node carried by ctx.
func (r *WorktreeRouter) DirtyTree(ctx context.Context, repo string) (bool, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return false, err
	}
	return host.DirtyTree(ctx, repo)
}

// Exists runs on the host of the node carried by ctx. A node that cannot be reached is an error, never "missing": its
// folders are not known here, and a caller must not take them for gone.
func (r *WorktreeRouter) Exists(ctx context.Context, path string) (bool, error) {
	host, err := r.hostOf(ctx)
	if err != nil {
		return false, err
	}
	return host.Exists(ctx, path)
}

// Remove runs on the host of the node carried by ctx.
func (r *WorktreeRouter) Remove(ctx context.Context, repo string, path string, branch string) error {
	host, err := r.hostOf(ctx)
	if err != nil {
		return err
	}
	return host.Remove(ctx, repo, path, branch)
}

// RemoveContainer runs on the host of the node carried by ctx.
func (r *WorktreeRouter) RemoveContainer(ctx context.Context, path string) error {
	host, err := r.hostOf(ctx)
	if err != nil {
		return err
	}
	return host.RemoveContainer(ctx, path)
}

// SweepOrphans is the sweep of this PC's trash and folders; it never runs on a node.
func (r *WorktreeRouter) SweepOrphans(ctx context.Context, keep []string) (int, error) {
	return r.local.SweepOrphans(ctx, keep)
}

// WaitForCleanup waits for this PC's background deletions; it never runs on a node.
func (r *WorktreeRouter) WaitForCleanup(ctx context.Context) {
	r.local.WaitForCleanup(ctx)
}
