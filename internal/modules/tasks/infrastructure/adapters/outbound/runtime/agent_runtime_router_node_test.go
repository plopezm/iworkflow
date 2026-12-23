package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// startRecorder counts the launches an adapter is asked for; any other method is the nil interface and panics.
type startRecorder struct {
	outbound.AgentRuntime
	starts int
}

func (r *startRecorder) Start(_ context.Context, _ models.TaskID, _ string, _ bool, _ models.LaunchOptions, _ inbound.AgentEventSink) error {
	r.starts++
	return nil
}

// A task on an irelay node is never run in chat: the node runs the TUI, and a chat launch has no node to run on. It is
// refused before any adapter is asked.
func TestNodeLaunchInChatIsRefusedAndNoAdapterIsAsked(t *testing.T) {
	t.Parallel()
	chat, tui := &startRecorder{}, &startRecorder{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{"claude": chat},
		map[string]outbound.AgentRuntime{"claude": tui})
	claude := mustRuntimeID(t, "claude")
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	err := router.Start(ctx, newTaskID(t), "/wt", false, models.LaunchOptions{Runtime: &claude}, &fakeEventSink{})

	require.ErrorContains(t, err, "solo ejecutan agentes en modo terminal")
	assert.Zero(t, chat.starts, "the chat adapter never runs a task of a node")
	assert.Zero(t, tui.starts, "the TUI adapter is not asked for a chat launch")
}

// A TUI launch on a node does not depend on the agents installed on this PC: the node runs its own program, so the
// resolver of this PC is not asked.
func TestNodeTUILaunchDoesNotAskThisPCsResolver(t *testing.T) {
	t.Parallel()
	tui := &startRecorder{}
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{"claude": &startRecorder{}},
		map[string]outbound.AgentRuntime{"claude": tui})
	router = router.WithResolver(func(context.Context, models.RuntimeID) (models.RuntimeID, error) {
		return models.RuntimeID{}, errors.New("no agent is installed on this PC")
	})
	claude := mustRuntimeID(t, "claude")
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	err := router.Start(ctx, newTaskID(t), "/wt", false, models.LaunchOptions{Runtime: &claude, Interactive: true}, &fakeEventSink{})

	require.NoError(t, err)
	assert.Equal(t, 1, tui.starts)
}

// nodeCapableRecorder is a TUI adapter whose program can run on a node: program is its name there, and "" when it cannot.
type nodeCapableRecorder struct {
	startRecorder
	program string
}

func (r *nodeCapableRecorder) NodeProgram() string { return r.program }

// The composition asks the router whether an agent runs on a node before a task is claimed: only a runtime whose terminal
// adapter can run its program on a node says so. An unknown runtime does not.
func TestRouterReportsWhichAgentsRunOnANode(t *testing.T) {
	t.Parallel()
	router := newInteractiveRouter(t,
		map[string]outbound.AgentRuntime{"claude": &startRecorder{}, "pi": &startRecorder{}},
		map[string]outbound.AgentRuntime{
			"claude": &nodeCapableRecorder{program: "claude"},
			"pi":     &nodeCapableRecorder{},
		})
	claude := mustRuntimeID(t, "claude")
	pi := mustRuntimeID(t, "pi")
	unknown := mustRuntimeID(t, "cursor")

	assert.True(t, router.RunsOnNode(claude))
	assert.False(t, router.RunsOnNode(pi))
	assert.False(t, router.RunsOnNode(unknown))
	program, ok := router.NodeProgram(claude)
	assert.True(t, ok)
	assert.Equal(t, "claude", program, "the node resolves Claude Code by its name")
}
