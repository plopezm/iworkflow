// Package remote holds the terminal adapters of the irelay nodes. The current slice has none: every node refuses.
package remote

import (
	"context"

	"github.com/google/uuid"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	"iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// UnavailableTerminals is the remote terminal adapter of the current slice: it refuses every node with
// terminalerrors.ErrNodeNotReady, because a task terminal on another PC is not available yet.
type UnavailableTerminals struct{}

var _ outbound.RemoteTerminals = UnavailableTerminals{}

// Open refuses the terminal without starting anything.
func (UnavailableTerminals) Open(context.Context, string, uuid.UUID, models.TerminalSize) (models.TerminalSession, error) {
	return models.TerminalSession{}, terminalerrors.ErrNodeNotReady
}
