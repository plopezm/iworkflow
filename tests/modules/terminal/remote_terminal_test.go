//go:build unix

// Integration tests of a task terminal that runs on an irelay node. An in-process node serves a real folder over the pinned
// mutual TLS channel, and the master opens the terminal through the same PTY registry the local terminals use.
package terminal_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/pty"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/remote"
)

// nodeLookup is the registry of the nodes the master dials, in memory.
type nodeLookup struct {
	nodes map[string]outbound.NodeEndpoint
}

func (l nodeLookup) Lookup(_ context.Context, id string) (outbound.NodeEndpoint, bool, error) {
	node, ok := l.nodes[id]
	return node, ok, nil
}

// startTerminalNode runs an irelay node that accepts only master, with one roots folder. It returns the endpoint the master
// dials and the node root. The node stops when the test ends.
func startTerminalNode(t *testing.T, master relayproto.Identity) (outbound.NodeEndpoint, string) {
	t.Helper()
	node, err := relayproto.NewIdentity("ana", time.Now())
	require.NoError(t, err)
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix-bug"), 0o750))
	roots, err := irelay.NewRoots([]string{root})
	require.NoError(t, err)
	ln, err := irelay.Listen(context.Background(), "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() {
		done <- irelay.ServeListener(ctx, ln, node, master.Fingerprint, roots, irelay.DefaultLimits(), irelay.NewEventHub(logger), logger)
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	return outbound.NodeEndpoint{ID: "node-ana", Name: "Ana", Address: ln.Addr().String(), Fingerprint: node.Fingerprint, Enabled: true}, root
}

// collectOutput reads the live output of an attachment until the session ends, and returns all of it.
func collectOutput(t *testing.T, output <-chan []byte) string {
	t.Helper()
	var got strings.Builder
	timeout := time.After(20 * time.Second)
	for {
		select {
		case chunk, ok := <-output:
			if !ok {
				return got.String()
			}
			got.Write(chunk)
		case <-timeout:
			require.FailNow(t, "the output did not end", "got %q", got.String())
		}
	}
}

// A task terminal on a node opens its shell in the task folder, its input, output and window size work as they do for a
// local terminal, and its exit code reaches the exit observer.
func TestTaskTerminalOnANodeBehavesLikeALocalOne(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, _ := startTerminalNode(t, master)
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	exits := make(chan *int32, 1)
	adapter.SetExitObserver(func(_ models.TerminalSessionID, code *int32) { exits <- code })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: endpoint.ID, NodePath: "ws/fix-bug"}
	session, err := terminals.Open(ctx, target, models.TerminalSize{Cols: 80, Rows: 24})
	require.NoError(t, err)
	assert.Equal(t, models.TerminalStatusRunning, session.Status)
	assert.Equal(t, "fix bug", session.WorkspaceName)

	attachment, err := adapter.Attach(ctx, session.ID)
	require.NoError(t, err)
	defer attachment.Detach()
	require.NoError(t, adapter.Resize(ctx, session.ID, models.TerminalSize{Cols: 100, Rows: 30}))
	require.NoError(t, adapter.Write(ctx, session.ID, []byte("pwd; stty size; exit 3\n")))
	output := string(attachment.Scrollback) + collectOutput(t, attachment.Output)

	assert.Contains(t, output, "fix-bug", "the shell starts in the task folder")
	assert.Contains(t, output, "30 100", "the window size of the session reaches the node's program")
	select {
	case code := <-exits:
		require.NotNil(t, code)
		assert.Equal(t, int32(3), *code)
	case <-time.After(20 * time.Second):
		require.FailNow(t, "the exit of the remote shell was not reported")
	}
	require.NoError(t, adapter.Close(ctx, session.ID))
}

// The node's refusals keep their meaning: a folder outside its roots is refused as the node answers it, and a node that is
// unknown or disabled is not ready. No session is registered for a refused open.
func TestTaskTerminalOnANodeKeepsTheRefusals(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, _ := startTerminalNode(t, master)
	disabled := endpoint
	disabled.ID, disabled.Enabled = "node-off", false
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint, disabled.ID: disabled}}, master)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	size := models.TerminalSize{Cols: 80, Rows: 24}

	_, err = terminals.Open(ctx, models.TaskTarget{NodeID: endpoint.ID, NodePath: "../escape"}, size)
	var refused *relayproto.RemoteError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, relayproto.CodeInvalidPath, refused.Code)

	_, err = terminals.Open(ctx, models.TaskTarget{NodeID: disabled.ID, NodePath: "ws/fix-bug"}, size)
	require.ErrorIs(t, err, terminalerrors.ErrNodeNotReady)
	_, err = terminals.Open(ctx, models.TaskTarget{NodeID: "node-missing", NodePath: "ws/fix-bug"}, size)
	require.ErrorIs(t, err, terminalerrors.ErrNodeNotReady)

	listed, err := adapter.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, listed, "a refused open registers no session")
}
