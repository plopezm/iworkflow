package outbound

import (
	"context"
	"errors"
	"fmt"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// RemoteWorktrees gives the worktree host of an irelay node: the git operations that run on that node. A node that
// cannot run tasks yet fails the resolution; the callers report it as werrors.ErrNodeNotReady.
type RemoteWorktrees interface {
	// ForNode returns the worktree host of the node nodeID.
	ForNode(nodeID string) (Worktree, error)
}

// ResolveNodeWorktree returns the worktree host of an irelay node. A missing remote port, or any failure to resolve the
// node, is werrors.ErrNodeNotReady; the cause is kept in the error chain when there is one.
//
//nolint:wrapcheck // A refusal already is werrors.ErrNodeNotReady and is returned as it is, so its text stays the user-visible one.
func ResolveNodeWorktree(remote RemoteWorktrees, nodeID string) (Worktree, error) {
	if remote == nil {
		return nil, werrors.ErrNodeNotReady
	}
	host, err := remote.ForNode(nodeID)
	if err == nil {
		if host == nil {
			// A resolution that gives no host and no error must not reach the callers as a nil Worktree.
			return nil, werrors.ErrNodeNotReady
		}
		return host, nil
	}
	if errors.Is(err, werrors.ErrNodeNotReady) {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %w", werrors.ErrNodeNotReady, err)
}

// worktreeNodeKey is the context key of the irelay node a worktree call runs on.
type worktreeNodeKey struct{}

// WithWorktreeNode returns ctx carrying the irelay node the worktree calls made with it run on. Worktree operations do
// not take the task, so the caller that knows the task sets its node here. An empty node is this PC.
func WithWorktreeNode(ctx context.Context, nodeID string) context.Context {
	return context.WithValue(ctx, worktreeNodeKey{}, nodeID)
}

// WorktreeNodeOf returns the irelay node carried by ctx, or the empty string for this PC.
func WorktreeNodeOf(ctx context.Context) string {
	nodeID, _ := ctx.Value(worktreeNodeKey{}).(string)
	return nodeID
}
