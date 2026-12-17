package application

import (
	"context"

	"github.com/google/uuid"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	"iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// OpenTaskTerminal opens a session in the worktree of a task.
type OpenTaskTerminal struct {
	pty   outbound.PtyPort
	paths outbound.TaskPathPort
	// remote opens the terminals of the tasks that run on an irelay node. Nil refuses them.
	remote outbound.RemoteTerminals
}

// NewOpenTaskTerminal builds the use case.
func NewOpenTaskTerminal(pty outbound.PtyPort, paths outbound.TaskPathPort) *OpenTaskTerminal {
	return &OpenTaskTerminal{pty: pty, paths: paths}
}

// SetRemoteTerminals sets the adapter that opens the terminals of the tasks on an irelay node. Nil, the default,
// refuses every such task.
func (u *OpenTaskTerminal) SetRemoteTerminals(remote outbound.RemoteTerminals) {
	u.remote = remote
}

// Execute resolves the task and spawns the session in its worktree, under the task's workspace. A task that runs on an
// irelay node opens its session on that node instead; no PTY is spawned on this PC for it.
func (u *OpenTaskTerminal) Execute(ctx context.Context, taskID uuid.UUID, size models.TerminalSize) (models.TerminalSession, error) {
	target, err := u.paths.Resolve(ctx, taskID)
	if err != nil {
		return models.TerminalSession{}, err //nolint:wrapcheck // port errors are domain errors; passed unchanged
	}
	if target.NodeID != "" {
		if u.remote == nil {
			return models.TerminalSession{}, terminalerrors.ErrNodeNotReady
		}
		session, err := u.remote.Open(ctx, target.NodeID, taskID, size)
		return session, err //nolint:wrapcheck // the remote adapter reports domain errors; passed unchanged
	}
	// Task sessions carry no color: the task title is not a workspace, so it is never marked.
	session, err := u.pty.Spawn(ctx, target.WorkspaceID, target.Name, noWorkspaceColor, target.Path, size)
	return session, err //nolint:wrapcheck // port errors are domain errors; passed unchanged
}
