package inbound

import (
	"context"
	"errors"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/presentation/pages"
)

// failureText is the message shown for a failed terminal request: the translated reason when the task runs on an
// irelay node whose terminal is not available, the error text otherwise.
func failureText(ctx context.Context, err error) string {
	if errors.Is(err, terminalerrors.ErrNodeNotReady) {
		return pages.NodeNotReadyText(ctx)
	}
	return err.Error()
}
