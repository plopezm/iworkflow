package remote

import (
	"context"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	"iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// UnavailableTerminals is the remote terminal adapter used when no irelay node is known: it refuses every node with
// terminalerrors.ErrNodeNotReady, because a task terminal on another PC cannot be reached.
type UnavailableTerminals struct{}

var _ outbound.RemoteTerminals = UnavailableTerminals{}

// Open refuses the terminal without starting anything.
func (UnavailableTerminals) Open(context.Context, models.TaskTarget, models.TerminalSize) (models.TerminalSession, error) {
	return models.TerminalSession{}, terminalerrors.ErrNodeNotReady
}

// OpenProgram refuses the program without starting anything.
func (UnavailableTerminals) OpenProgram(context.Context, models.TaskTarget, models.TerminalSize, models.NodeProgram) (models.TerminalSession, error) {
	return models.TerminalSession{}, terminalerrors.ErrNodeNotReady
}
