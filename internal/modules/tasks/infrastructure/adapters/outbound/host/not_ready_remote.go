package host

import (
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NotReadyRemoteWorktrees is the remote host of the current slice: it refuses every irelay node, because running a
// task on another PC is not available yet. The real node adapters replace it.
type NotReadyRemoteWorktrees struct{}

var _ outbound.RemoteWorktrees = NotReadyRemoteWorktrees{}

// ForNode refuses the node with werrors.ErrNodeNotReady.
func (NotReadyRemoteWorktrees) ForNode(string) (outbound.Worktree, error) {
	return nil, werrors.ErrNodeNotReady
}
