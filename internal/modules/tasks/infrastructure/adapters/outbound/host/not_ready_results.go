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

// ReleaseResult releases nothing: without a node lookup no result ref can exist on this master.
func (NotReadyNodeResults) ReleaseResult(context.Context, string, string) error {
	return nil
}

// HasResult refuses the check with werrors.ErrNodeNotReady: without a node lookup the result sync cannot tell a lost
// worktree from one it already released, so it fails closed.
func (NotReadyNodeResults) HasResult(context.Context, string, string) (bool, error) {
	return false, werrors.ErrNodeNotReady
}

// ListResults answers no refs: a composition without irelay nodes keeps no node result, so there is nothing to release.
func (NotReadyNodeResults) ListResults(context.Context, string) ([]string, error) {
	return nil, nil
}

// ResultHead refuses the read with werrors.ErrNodeNotReady: without a node lookup no result ref can be read.
func (NotReadyNodeResults) ResultHead(context.Context, string, string) (string, error) {
	return "", werrors.ErrNodeNotReady
}
