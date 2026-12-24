package outbound

import (
	"context"

	"iworkflow/internal/modules/terminal/domain/models"
)

// RemoteTerminals opens the terminal of a task on the irelay node the task runs on. The sessions of a task on a node
// live on that node, so this PC never spawns them.
type RemoteTerminals interface {
	// Open starts a terminal in target.NodePath on the node target.NodeID, with the given size, and registers the session
	// it opened, so the terminal ports reach it like a local one.
	Open(ctx context.Context, target models.TaskTarget, size models.TerminalSize) (models.TerminalSession, error)
	// OpenProgram starts program in target.NodePath on the node target.NodeID, instead of the login shell, and registers
	// its session the same way. The node resolves the program by its name and refuses one it does not have.
	OpenProgram(ctx context.Context, target models.TaskTarget, size models.TerminalSize, program models.NodeProgram) (models.TerminalSession, error)
}
