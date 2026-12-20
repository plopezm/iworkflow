package host

import (
	"context"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NotReadyNodeResults is the result port of a composition without irelay nodes: it refuses every node, as the remote
// worktree host does, so a result left on a node is never reported as synced. The sync keeps such a task pending.
type NotReadyNodeResults struct{}

var _ outbound.NodeResults = NotReadyNodeResults{}

// FetchBranch refuses the node with werrors.ErrNodeNotReady.
func (NotReadyNodeResults) FetchBranch(context.Context, string, string, string, string, string) (string, error) {
	return "", werrors.ErrNodeNotReady
}

// HasResult refuses the check with werrors.ErrNodeNotReady: without a node lookup the result sync cannot tell a lost
// worktree from one it already released, so it fails closed.
func (NotReadyNodeResults) HasResult(context.Context, string, string) (bool, error) {
	return false, werrors.ErrNodeNotReady
}
