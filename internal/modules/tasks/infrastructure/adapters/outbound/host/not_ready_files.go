package host

import (
	"context"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NotReadyNodeFiles is the file port of the nodes when no node is reachable: every node is refused, so a node task's file is
// never read from or written to this PC.
type NotReadyNodeFiles struct{}

var _ outbound.NodeFiles = NotReadyNodeFiles{}

// ReadFile refuses the node with werrors.ErrNodeNotReady.
func (NotReadyNodeFiles) ReadFile(context.Context, string, string, string) (models.TaskFileContent, error) {
	return models.TaskFileContent{}, werrors.ErrNodeNotReady
}

// WriteFile refuses the node with werrors.ErrNodeNotReady.
func (NotReadyNodeFiles) WriteFile(context.Context, string, string, string, string, string, string) error {
	return werrors.ErrNodeNotReady
}
