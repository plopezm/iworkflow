package inbound_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/inbound"
)

// remoteTask resolves a task whose terminal runs on the irelay node node-ana.
func remoteTask(context.Context, uuid.UUID) (*models.TaskTarget, error) {
	return &models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: "node-ana"}, nil
}

// Opening the terminal of a task on another PC answers the fragment with its translated reason, not a server error, and
// opens no local session.
func TestOpenTaskOnAnotherPCSaysItIsNotAvailableYet(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	router := newRouter(t, pty, nothingFound, remoteTask)

	status, body := send(t, router, http.MethodPost, "/terminal/tasks/"+uuid.New().String()+"/open")

	require.Equal(t, http.StatusOK, status)
	require.Contains(t, body, "The terminal of a task that runs on another PC is not available yet")
	require.Empty(t, pty.spawned)
}

// A node that is not available maps to 503 on the WebSocket and the HTTP status helpers, never to 500.
func TestNodeNotReadyMapsToServiceUnavailable(t *testing.T) {
	t.Parallel()
	require.Equal(t, http.StatusServiceUnavailable, inbound.StatusFor(terminalerrors.ErrNodeNotReady))
}
