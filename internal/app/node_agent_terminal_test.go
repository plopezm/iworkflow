package app

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
	terminalmodels "iworkflow/internal/modules/terminal/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	terminalresolver "iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/resolver"
)

// fakeNodeRemote opens the programs of the nodes in memory: it records what it was asked and answers with session.
type fakeNodeRemote struct {
	session  terminalmodels.TerminalSession
	err      error
	programs []terminalmodels.NodeProgram
	targets  []terminalmodels.TaskTarget
	sizes    []terminalmodels.TerminalSize
}

func (f *fakeNodeRemote) Open(context.Context, terminalmodels.TaskTarget, terminalmodels.TerminalSize) (terminalmodels.TerminalSession, error) {
	return terminalmodels.TerminalSession{}, errors.New("the login shell is not used by an agent launch")
}

func (f *fakeNodeRemote) OpenProgram(_ context.Context, target terminalmodels.TaskTarget, size terminalmodels.TerminalSize, program terminalmodels.NodeProgram) (terminalmodels.TerminalSession, error) {
	f.targets = append(f.targets, target)
	f.sizes = append(f.sizes, size)
	f.programs = append(f.programs, program)
	if f.err != nil {
		return terminalmodels.TerminalSession{}, f.err
	}
	return f.session, nil
}

// nodeBridgeFixture is the bridge over the fake port, with a task whose target names node and folder, and the exits.
type nodeBridgeFixture struct {
	pty     *fakeTerminalPty
	bridge  *terminalAgentBridge
	nodes   *nodeAgentTerminal
	remote  *fakeNodeRemote
	task    tasksmodels.TaskID
	nodeID  string
	targets func() (*terminalmodels.TaskTarget, error)
	exits   []exitRecord
}

func newNodeBridgeFixture(t *testing.T) *nodeBridgeFixture {
	t.Helper()
	task, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	fx := &nodeBridgeFixture{task: task, nodeID: "node-ana", pty: &fakeTerminalPty{nextID: uuid.New()}, remote: &fakeNodeRemote{}}
	workspace := uuid.New()
	resolve := terminalresolver.TaskResolver(func(_ context.Context, id uuid.UUID) (*terminalmodels.TaskTarget, error) {
		if id != task.UUID() {
			return nil, errors.New("unknown task")
		}
		if fx.targets != nil {
			return fx.targets()
		}
		return &terminalmodels.TaskTarget{WorkspaceID: workspace, Name: "Arregla el login", NodeID: fx.nodeID, NodePath: "ws/fix-login"}, nil
	})
	fx.bridge = newTerminalAgentBridge(fx.pty, resolve)
	fx.bridge.SetExitHandler(func(taskID tasksmodels.TaskID, code *int32) {
		fx.exits = append(fx.exits, exitRecord{taskID: taskID, code: code})
	})
	fx.nodes = newDetachedNodeAgentTerminal(fx.bridge)
	fx.nodes.attach(fx.remote)
	return fx
}

// The agent of a task on a node runs in a session of the node that is registered for the task, so the task's terminal
// shows it, and its exit reaches the task like a local agent's. Nothing is spawned on this PC.
func TestNodeAgentSessionIsRegisteredForItsTask(t *testing.T) {
	t.Parallel()
	fx := newNodeBridgeFixture(t)
	session := uuid.New()
	fx.remote.session = terminalmodels.TerminalSession{ID: terminalmodels.TerminalSessionIDFromUUID(session)}

	id, err := fx.nodes.SpawnOnNode(context.Background(), fx.task, tasksoutbound.NodeProgram{Name: "claude", Args: []string{"--continue"}, Hook: "claude"})

	require.NoError(t, err)
	assert.Equal(t, session.String(), id)
	require.Len(t, fx.remote.programs, 1)
	assert.Equal(t, terminalmodels.NodeProgram{Name: "claude", Args: []string{"--continue"}, Hook: "claude"}, fx.remote.programs[0])
	assert.Equal(t, "ws/fix-login", fx.remote.targets[0].NodePath, "the program starts in the task folder of the node")
	assert.Equal(t, terminalAgentSize, fx.remote.sizes[0])
	assert.Empty(t, fx.pty.spawned, "no local session is spawned for a node agent")
	got, ok := fx.bridge.SessionOf(fx.task)
	require.True(t, ok)
	assert.Equal(t, session.String(), got, "the task shows the session of its node agent")

	fx.pty.exit(terminalmodels.TerminalSessionIDFromUUID(session), int32Of(5))
	assert.Equal(t, []exitRecord{{taskID: fx.task, code: int32Of(5)}}, fx.exits)
}

// A task without a node has no node agent: the launch is refused and nothing is opened.
func TestNodeAgentRefusesATaskThatIsNotOnANode(t *testing.T) {
	t.Parallel()
	fx := newNodeBridgeFixture(t)
	fx.nodeID = ""

	_, err := fx.nodes.SpawnOnNode(context.Background(), fx.task, tasksoutbound.NodeProgram{Name: "claude"})

	require.Error(t, err)
	assert.Empty(t, fx.remote.programs)
}

// A task whose folder on its node is unknown is refused before the node is asked.
func TestNodeAgentRefusesATaskWithoutAFolderOnItsNode(t *testing.T) {
	t.Parallel()
	fx := newNodeBridgeFixture(t)
	fx.targets = func() (*terminalmodels.TaskTarget, error) {
		return &terminalmodels.TaskTarget{NodeID: "node-ana"}, nil
	}

	_, err := fx.nodes.SpawnOnNode(context.Background(), fx.task, tasksoutbound.NodeProgram{Name: "claude"})

	require.Error(t, err)
	assert.Empty(t, fx.remote.programs)
}

// Before the terminal module is attached there is no node agent: the launch is refused, not run anywhere.
func TestNodeAgentIsRefusedUntilTheTerminalModuleIsAttached(t *testing.T) {
	t.Parallel()
	fx := newNodeBridgeFixture(t)
	detached := newDetachedNodeAgentTerminal(fx.bridge)

	_, err := detached.SpawnOnNode(context.Background(), fx.task, tasksoutbound.NodeProgram{Name: "claude"})

	require.ErrorIs(t, err, errTerminalNotReady)
	assert.Empty(t, fx.remote.programs)
}

// The node's refusal, for example a program it does not have, reaches the caller with its text.
func TestNodeAgentKeepsTheRefusalOfTheNode(t *testing.T) {
	t.Parallel()
	fx := newNodeBridgeFixture(t)
	fx.remote.err = errors.New("el programa claude no está instalado en el nodo")

	_, err := fx.nodes.SpawnOnNode(context.Background(), fx.task, tasksoutbound.NodeProgram{Name: "claude"})

	require.ErrorContains(t, err, "no está instalado en el nodo")
	_, ok := fx.bridge.SessionOf(fx.task)
	assert.False(t, ok, "a refused launch registers no session")
}

var _ tasksoutbound.NodeAgentTerminal = (*nodeAgentTerminal)(nil)
var _ terminaloutbound.ExitObserving = (*fakeTerminalPty)(nil)
