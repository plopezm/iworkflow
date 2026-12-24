package tasks_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/irelay"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// The master opens the event stream of a node the pinned channel reaches, and the stream ends when the master closes it.
func TestRelayRemoteOpensTheEventStreamOfANode(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, _ := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))

	stream, err := remote.OpenNodeEvents(context.Background(), endpoint.ID)
	require.NoError(t, err)
	require.NoError(t, stream.Close())
	_, err = stream.Next()
	assert.Error(t, err, "a stream the master closed yields no more events")
}

// oneNodeCatalog lists one enabled node.
type oneNodeCatalog struct{ id string }

func (c oneNodeCatalog) Enabled(context.Context) ([]outbound.NodeOption, error) {
	return []outbound.NodeOption{{ID: c.id, Name: "Ana"}}, nil
}

func (c oneNodeCatalog) Get(context.Context, string) (outbound.NodeOption, bool, error) {
	return outbound.NodeOption{ID: c.id, Name: "Ana"}, true, nil
}

// worktreeIndex maps "node|worktree" to a task.
type worktreeIndex map[string]models.TaskID

func (w worktreeIndex) TaskAt(_ context.Context, nodeID string, worktree string) (models.TaskID, bool, error) {
	id, ok := w[nodeID+"|"+worktree]
	return id, ok, nil
}

// channelSink hands each event it receives to a channel the test reads.
type channelSink struct{ got chan models.AgentEvent }

var _ inbound.AgentEventSink = (*channelSink)(nil)

func (s *channelSink) Handle(_ context.Context, _ models.TaskID, event models.AgentEvent) {
	s.got <- event
}

// sleepOrStop waits d, or returns the context error when it ends first.
func sleepOrStop(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// The hook of an agent on a node appends its lines to the events file of the task; the node publishes them on its event
// stream, and the master hands them to the sink as the agent events of the task. Nothing else is sent: no credentials
// travel with an event.
func TestRelayEventsReachTheMasterThroughTheNodeProducer(t *testing.T) {
	master, worktrees := newMaster(t)
	endpoint, nodeRoot, hub := startRelayNodeWithHub(t, master, true)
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

	// The master subscribes when its stream opens; an event published before that is not replayed.
	require.Eventually(t, func() bool { return hub.Subscribers() > 0 }, 10*time.Second, time.Millisecond)
	dir := filepath.Join(nodeRoot, "relay-cache", "agent-events")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, irelay.EventsFileName("ws/task-1")), []byte(`{"type":"agent_start"}`+"\n"), 0o600))

	select {
	case event := <-sink.got:
		assert.Equal(t, models.RunStarted{}, event)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the agent event did not reach the master")
	}
	cancel()
	require.NoError(t, <-done)
}

// The hook command an agent runs on a node (`irelay side-channel`, which runs the same translation as this PC's hook) appends
// its lines to the events file of the task; the node streams them and the master hands them to the sink of the remote task.
// This is the real path of a hook line: the line is written by the hook, not by the test.
func TestRelayHookLineWrittenByTheNodeHookCommandReachesTheMasterSink(t *testing.T) {
	master, worktrees := newMaster(t)
	endpoint, nodeRoot, hub := startRelayNodeWithHub(t, master, true)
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

	dir := filepath.Join(nodeRoot, "relay-cache", "agent-events")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	events := filepath.Join(dir, irelay.EventsFileName("ws/task-1"))
	// The agent's hook receives its payload on stdin and appends the translated lines to the task's events file.
	require.NoError(t, sidechannel.RunHook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), events))

	select {
	case event := <-sink.got:
		assert.Equal(t, models.RunStarted{}, event, "the hook's line reaches the master as the agent event of the task")
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the hook line did not reach the master")
	}
	cancel()
	require.NoError(t, <-done)
}
