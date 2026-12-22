//go:build unix

// Tests of an agent program that runs on an irelay node in a terminal session of this PC. The node starts the program
// the master names, in the task folder, and the session is registered like a local one.
package terminal_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/terminal/domain/models"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/pty"
	"iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/remote"
)

// An agent program named by the master runs on the node in the task folder, and its output reaches the session.
func TestAgentProgramOnANodeRunsInTheTaskFolder(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, _ := startTerminalNode(t, master)
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: endpoint.ID, NodePath: "ws/fix-bug"}
	session, err := terminals.OpenProgram(ctx, target, models.TerminalSize{Cols: 80, Rows: 24}, models.NodeProgram{Name: "sh", Args: []string{"-c", "pwd"}})
	require.NoError(t, err)
	assert.Equal(t, models.TerminalStatusRunning, session.Status)
	assert.Equal(t, "fix bug", session.WorkspaceName)

	attachment, err := adapter.Attach(ctx, session.ID)
	require.NoError(t, err)
	defer attachment.Detach()
	output := string(attachment.Scrollback) + collectOutput(t, attachment.Output)
	assert.Contains(t, output, "fix-bug", "the program starts in the task folder on the node")
	require.NoError(t, adapter.Close(ctx, session.ID))
}

// A program the node does not have is refused by its name, as the node answers it; it is not a node that is not ready.
func TestAgentProgramThatTheNodeLacksIsRefusedByItsName(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, _ := startTerminalNode(t, master)
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)

	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: endpoint.ID, NodePath: "ws/fix-bug"}
	_, err = terminals.OpenProgram(context.Background(), target, models.TerminalSize{Cols: 80, Rows: 24}, models.NodeProgram{Name: "irelay-no-such-agent"})

	require.Error(t, err)
	assert.ErrorContains(t, err, "irelay-no-such-agent")
	assert.ErrorContains(t, err, "no está instalado en este nodo")
	assert.NotContains(t, err.Error(), "node is not ready")
}

// The hook of a Claude launch is installed on the node: the settings file is written under the node cache, and the node
// passes it to the program with its own path, which the master never sees.
func TestAgentProgramWithItsHookInstallsTheSettingsOnTheNode(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, root := startTerminalNode(t, master)
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: endpoint.ID, NodePath: "ws/fix-bug"}
	// echo prints its arguments: the first one the node adds is --settings, followed by the path of the settings file.
	session, err := terminals.OpenProgram(ctx, target, models.TerminalSize{Cols: 80, Rows: 24}, models.NodeProgram{Name: "echo", Args: []string{"done"}, Hook: "claude"})
	require.NoError(t, err)
	attachment, err := adapter.Attach(ctx, session.ID)
	require.NoError(t, err)
	defer attachment.Detach()
	output := string(attachment.Scrollback) + collectOutput(t, attachment.Output)

	assert.Contains(t, output, "--settings", "the node passes the settings to the program")
	assert.Regexp(t, `relay-cache/agent-hooks/[0-9a-f]+/claude-settings-[0-9a-f]{16}\.json`, output, "each launch has its own settings file under the node cache")
	assert.Contains(t, output, "done")
	require.NoError(t, adapter.Close(ctx, session.ID))
	// The launch removes its own settings when it ends, so a finished launch leaves none behind.
	assert.Eventually(t, func() bool { return !settingsFileUnder(t, root) }, 10*time.Second, 50*time.Millisecond, "the settings of an ended launch are removed from the node")
}

// settingsFileUnder reports whether a Claude settings file is under root. Each launch writes its own file, named with a
// random suffix, so the name is matched by its prefix and suffix; the single file older nodes wrote is matched too.
func settingsFileUnder(t *testing.T, root string) bool {
	t.Helper()
	found := false
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if !entry.IsDir() && (name == "claude-settings.json" || (strings.HasPrefix(name, "claude-settings-") && strings.HasSuffix(name, ".json"))) {
			found = true
		}
		return nil
	}))
	return found
}

// A program the node does not have is refused before the node writes anything for it: no hook settings are left under the
// node cache for a launch that never starts.
func TestAgentProgramRefusedByItsNameLeavesNoHookSettings(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, root := startTerminalNode(t, master)
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)

	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: endpoint.ID, NodePath: "ws/fix-bug"}
	_, err = terminals.OpenProgram(context.Background(), target, models.TerminalSize{Cols: 80, Rows: 24}, models.NodeProgram{Name: "irelay-no-such-agent", Hook: "claude"})

	require.Error(t, err)
	assert.False(t, settingsFileUnder(t, root), "a refused launch writes no settings on the node")
}

// Closing the session of a remote agent program ends the program on the node. The program is the agent of the task: a
// session closed on this PC must not leave it running on the node with nobody attached to it.
func TestClosingAnAgentProgramSessionKillsItOnTheNode(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	endpoint, root := startTerminalNode(t, master)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "stop-me"), 0o750))
	adapter := pty.NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	terminals := remote.NewTerminals(adapter, nodeLookup{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master)
	pidFile := filepath.Join(t.TempDir(), "agent.pid")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	target := models.TaskTarget{WorkspaceID: uuid.New(), Name: "stop me", NodeID: endpoint.ID, NodePath: "ws/stop-me"}
	// The program records its pid and then runs on, as a long agent does; exec keeps the recorded pid the program's own.
	script := "echo $$ > '" + pidFile + "'; exec sleep 300"
	session, err := terminals.OpenProgram(ctx, target, models.TerminalSize{Cols: 80, Rows: 24}, models.NodeProgram{Name: "sh", Args: []string{"-c", script}})
	require.NoError(t, err)
	require.Equal(t, models.TerminalStatusRunning, session.Status)

	var pid int
	require.Eventually(t, func() bool {
		data, readErr := os.ReadFile(pidFile)
		if readErr != nil {
			return false
		}
		parsed, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
		pid = parsed
		return parseErr == nil && pid > 0
	}, 20*time.Second, 20*time.Millisecond, "the program started on the node")
	require.True(t, processAlive(pid), "the program runs before the session closes")

	require.NoError(t, adapter.Close(ctx, session.ID))

	assert.Eventually(t, func() bool { return !processAlive(pid) }, 15*time.Second, 50*time.Millisecond,
		"closing the session kills the agent program on the node")
}

// processAlive reports whether a process with pid still runs. A process that has ended, or was reaped, is not alive.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
