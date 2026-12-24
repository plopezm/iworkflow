package tasks_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// failingNodeCatalog is a node catalog whose reads all fail, as a broken registry does.
type failingNodeCatalog struct {
	err error
}

// Enabled reports the failure.
func (c failingNodeCatalog) Enabled(context.Context) ([]outbound.NodeOption, error) {
	return nil, c.err
}

// Get reports the failure.
func (c failingNodeCatalog) Get(context.Context, string) (outbound.NodeOption, bool, error) {
	return outbound.NodeOption{}, false, c.err
}

// lockedBuffer collects the log lines written from any goroutine.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p under the lock.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns what was written so far.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A failed read of the node catalog does not break the edit form: the form still renders, and the read failure is
// logged as a warning. It is not parallel because it swaps the process-wide default logger.
func TestEditFormRendersAndWarnsWhenTheNodeCatalogFails(t *testing.T) {
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, t.TempDir())
	fields := createFields(workspaceID)
	fields["node_id"] = []string{"node-ana"}
	recorder, _ := doMultipart(t, boardRouterWithNodes(t, repo, nodeCatalogOf{{ID: "node-ana", Name: "Ana"}}), "/board/tasks", fields, nil)
	require.Equal(t, http.StatusOK, recorder.Code)
	var id string
	require.NoError(t, repo.DB.QueryRowContext(context.Background(), "SELECT id FROM tasks").Scan(&id))

	var logs lockedBuffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	module := boardModuleWithNodes(t, repo, failingNodeCatalog{err: errors.New("registro caído")})
	var body strings.Builder
	rendered := false
	for _, route := range module.Tabs() {
		if route.Name == "task_edit" {
			require.NoError(t, route.Render(context.Background(), dock.Params{"id": id}).Render(context.Background(), &body))
			rendered = true
		}
	}
	require.True(t, rendered, "the edit tab must be mounted")
	assert.NotEmpty(t, body.String(), "the form renders even when the node catalog fails")

	assert.Contains(t, logs.String(), "level=WARN", "a failed catalog read is logged as a warning")
	assert.Contains(t, logs.String(), "registro caído", "the warning carries the read error")
}
