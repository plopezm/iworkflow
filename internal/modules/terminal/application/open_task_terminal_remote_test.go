package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/terminal/application"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
)

// remoteOpen is one open request a remote node received.
type remoteOpen struct {
	nodeID string
	taskID uuid.UUID
	size   models.TerminalSize
}

// fakeRemoteTerminals records the opens it receives and answers with session and err.
type fakeRemoteTerminals struct {
	opens   []remoteOpen
	session models.TerminalSession
	err     error
}

func (f *fakeRemoteTerminals) Open(_ context.Context, nodeID string, taskID uuid.UUID, size models.TerminalSize) (models.TerminalSession, error) {
	f.opens = append(f.opens, remoteOpen{nodeID: nodeID, taskID: taskID, size: size})
	return f.session, f.err
}

// remoteTaskPaths resolves a task whose terminal runs on the node node-ana.
func remoteTaskPaths() *fakeTaskPaths {
	return &fakeTaskPaths{found: true, target: models.TaskTarget{WorkspaceID: uuid.New(), Name: "fix bug", NodeID: "node-ana"}}
}

// A task on an irelay node opens its terminal on that node: this PC spawns no local PTY.
func TestOpenTaskTerminalAsksTheNodeForARemoteTask(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	remote := &fakeRemoteTerminals{err: terminalerrors.ErrNodeNotReady}
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths())
	useCase.SetRemoteTerminals(remote)
	taskID := uuid.New()

	_, err := useCase.Execute(context.Background(), taskID, testSize)

	require.ErrorIs(t, err, terminalerrors.ErrNodeNotReady)
	assert.Empty(t, pty.spawnCalls, "no local PTY is spawned for a remote task")
	assert.Equal(t, []remoteOpen{{nodeID: "node-ana", taskID: taskID, size: testSize}}, remote.opens)
}

// Without a remote adapter a remote task is refused the same way, and still no local PTY is spawned.
func TestOpenTaskTerminalRefusesARemoteTaskWithoutARemoteAdapter(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths())

	_, err := useCase.Execute(context.Background(), uuid.New(), testSize)

	require.ErrorIs(t, err, terminalerrors.ErrNodeNotReady)
	assert.Empty(t, pty.spawnCalls)
}

// The session the node opened is returned as it is.
func TestOpenTaskTerminalReturnsTheSessionOpenedByTheNode(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	expected := models.TerminalSession{ID: models.NewTerminalSessionID(), Status: models.TerminalStatusRunning}
	remote := &fakeRemoteTerminals{session: expected}
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths())
	useCase.SetRemoteTerminals(remote)

	session, err := useCase.Execute(context.Background(), uuid.New(), testSize)

	require.NoError(t, err)
	assert.Equal(t, expected, session)
	assert.Empty(t, pty.spawnCalls)
}

// PRESERVE: a local task keeps spawning on this PC even when a remote adapter is set.
func TestOpenTaskTerminalKeepsSpawningLocallyWithARemoteAdapterSet(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	remote := &fakeRemoteTerminals{}
	paths := &fakeTaskPaths{found: true, target: models.TaskTarget{Name: "t", Path: "/tmp/wt"}}
	useCase := application.NewOpenTaskTerminal(pty, paths)
	useCase.SetRemoteTerminals(remote)

	_, err := useCase.Execute(context.Background(), uuid.New(), testSize)

	require.NoError(t, err)
	assert.Len(t, pty.spawnCalls, 1)
	assert.Empty(t, remote.opens)
}
