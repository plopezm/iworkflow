package outbound

import (
	"context"

	"github.com/google/uuid"

	"iworkflow/internal/modules/terminal/domain/models"
)

// RemoteTerminals opens the terminal of a task on the irelay node the task runs on. The sessions of a task on a node
// live on that node, so this PC never spawns them.
type RemoteTerminals interface {
	// Open starts the terminal of taskID on the node nodeID with the given size, and returns the session it opened.
	Open(ctx context.Context, nodeID string, taskID uuid.UUID, size models.TerminalSize) (models.TerminalSession, error)
}
