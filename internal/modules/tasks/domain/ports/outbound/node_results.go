package outbound

import (
	"context"
	"errors"
	"regexp"
)

// NodeResults brings the work a node holds for a task back to the master (S10). The node never pushes and never gets
// credentials: the master pulls the branch as a bundle and keeps its copy in its own repository.
type NodeResults interface {
	// FetchBranch downloads the task branch of the node's worktree at worktreePath and stores its tip as ref in the
	// repository repoPath. It returns the head the node named, which the caller compares with the node before it lets
	// the node remove the worktree (WithConfirmedHead).
	FetchBranch(ctx context.Context, nodeID string, repoPath string, worktreePath string, branch string, ref string) (string, error)
	// HasResult reports whether the master repository repoPath holds ref. It reads only the master repository: a node that
	// is offline does not change the answer.
	HasResult(ctx context.Context, repoPath string, ref string) (bool, error)
	// ReleaseResult deletes ref from the repository repoPath once the task is merged or discarded. A ref that is not there
	// is not an error. It never touches a node.
	ReleaseResult(ctx context.Context, repoPath string, ref string) error
	// ListResults returns the result refs the repository repoPath holds (refs/relay/...). It reads only the master
	// repository: a node is never asked. It is how a release that failed is found again.
	ListResults(ctx context.Context, repoPath string) ([]string, error)
	// ResultHead returns the commit that ref names in the repository repoPath. It reads only the master repository.
	ResultHead(ctx context.Context, repoPath string, ref string) (string, error)
}

// ErrNodeBranchGone means the node no longer has the task branch: its worktree is still there, but the branch it was
// created on is gone. FetchBranch returns it wrapped, so the sync can tell it from an unreachable node.
var ErrNodeBranchGone = errors.New("el nodo ya no tiene la rama de la tarea")

// confirmedHeadKey is the context key of the head the master confirmed as its copy of a node branch.
type confirmedHeadKey struct{}

// WithConfirmedHead returns ctx carrying the head the master confirmed. A node removes a worktree only while its branch is
// still at that commit; a removal without one is not confirmed and removes the worktree as it always did.
func WithConfirmedHead(ctx context.Context, head string) context.Context {
	return context.WithValue(ctx, confirmedHeadKey{}, head)
}

// ConfirmedHeadOf returns the head carried by ctx, or the empty string when none was confirmed.
func ConfirmedHeadOf(ctx context.Context) string {
	head, _ := ctx.Value(confirmedHeadKey{}).(string)
	return head
}

// resultRefPart is one component of a result ref: the node or the task identifier, which must be safe in a ref name.
var resultRefPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ErrUnsafeResultRef means a node or task identifier cannot name a ref.
var ErrUnsafeResultRef = errors.New("el identificador no sirve para nombrar la copia del nodo")

// NodeResultRef is the ref under which the master keeps the copy of a task branch from a node: refs/relay/<node>/<task>.
// It refuses any identifier that is not a safe ref component.
func NodeResultRef(nodeID string, taskID string) (string, error) {
	if !resultRefPart.MatchString(nodeID) || !resultRefPart.MatchString(taskID) {
		return "", ErrUnsafeResultRef
	}
	return "refs/relay/" + nodeID + "/" + taskID, nil
}
