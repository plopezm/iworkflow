package tasks_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// piShim stands for pi on the node: it writes one lifecycle line to the side channel the node set for it (IWF_SIDE_CHANNEL),
// as the extension the node installs does, and exits. The real extension is checked by its own parity test.
func piShim(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pi")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"agent_start\"}' >> \"$IWF_SIDE_CHANNEL\"\n"
	require.NoError(t, os.WriteFile(path, []byte(script), 0o700))
	return path
}

// A pi program on a node, opened with the pi hook, runs the node's own pi in the task folder; the side channel the node sets
// reaches the master as the agent event of the task. The program's exit is the end of its stream.
func TestRelayPiProgramOnANodeReportsItsSideChannelToTheMaster(t *testing.T) {
	master, worktrees := newMaster(t)
	endpoint, nodeRoot, hub := startRelayNodeWithBins(t, master, true, map[string]string{"pi": piShim(t)})
	require.NoError(t, os.MkdirAll(filepath.Join(nodeRoot, "ws", "task-1"), 0o750))
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	taskID := models.TaskIDFromUUID(uuid.New())
	sink := &channelSink{got: make(chan models.AgentEvent, 8)}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- background.RunNodeEvents(ctx, background.NodeEventsConfig{
			Nodes:  oneNodeCatalog{id: endpoint.ID},
			Events: remote,
			Tasks:  worktreeIndex{endpoint.ID + "|ws/task-1": taskID},
			Sink:   sink,
			Sleep:  sleepOrStop,
			Tick:   time.Hour,
		})
	}()
	require.Eventually(t, func() bool { return hub.Subscribers() > 0 }, 10*time.Second, time.Millisecond)

	term, err := relayproto.OpenTerminal(ctx, relayproto.NewClient(master, endpoint.Fingerprint), "https://"+endpoint.Address, relayproto.TerminalOpen{
		Path: "ws/task-1", Name: "pi", Hook: relayproto.TerminalHookPi, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the program has ended; the close error is not the answer
	_, err = io.Copy(io.Discard, term)
	require.NoError(t, err)
	code, ended := term.ExitCode()
	require.True(t, ended)
	assert.Equal(t, 0, code)

	select {
	case event := <-sink.got:
		assert.Equal(t, models.RunStarted{}, event, "the pi side channel reaches the master as the agent event of the task")
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the pi side channel did not reach the master")
	}
	cancel()
	require.NoError(t, <-done)
}
