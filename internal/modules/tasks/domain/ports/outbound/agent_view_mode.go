package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// AgentViewModeDefault gives the view mode a new task takes when the input does not name one: the user's
// default agent mode preference.
type AgentViewModeDefault interface {
	// Default returns the mode the user prefers for new tasks; chat until a choice is stored.
	Default(ctx context.Context) (models.AgentViewMode, error)
}
