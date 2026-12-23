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

// fakeRemoteTerminals records the targets it is asked to open and answers with session and err.
type fakeRemoteTerminals struct {
	targets []models.TaskTarget
	sizes   []models.TerminalSize
	session models.TerminalSession
	err     error
}

func (f *fakeRemoteTerminals) Open(_ context.Context, target models.TaskTarget, size models.TerminalSize) (models.TerminalSession, error) {
	f.targets = append(f.targets, target)
	f.sizes = append(f.sizes, size)
	return f.session, f.err
}

// OpenProgram is not used by the task terminal, which opens the login shell; it refuses so a test that reaches it fails.
func (f *fakeRemoteTerminals) OpenProgram(context.Context, models.TaskTarget, models.TerminalSize, models.NodeProgram) (models.TerminalSession, error) {
	return models.TerminalSession{}, terminalerrors.ErrNodeNotReady
}

// remoteTaskPaths resolves a task whose terminal runs on the node node-ana, in the node folder ws/fix-bug.
func remoteTaskPaths(workspaceID uuid.UUID) *fakeTaskPaths {
	return &fakeTaskPaths{found: true, target: models.TaskTarget{WorkspaceID: workspaceID, Name: "fix bug", NodeID: "node-ana", NodePath: "ws/fix-bug"}}
}

// A task on an irelay node opens its terminal on that node with the target the node needs: this PC spawns no local PTY.
func TestOpenTaskTerminalAsksTheNodeForARemoteTask(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	remote := &fakeRemoteTerminals{err: terminalerrors.ErrNodeNotReady}
	workspaceID := uuid.New()
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths(workspaceID))
	useCase.SetRemoteTerminals(remote)

	_, err := useCase.Execute(context.Background(), uuid.New(), testSize)

	require.ErrorIs(t, err, terminalerrors.ErrNodeNotReady)
	assert.Empty(t, pty.spawnCalls, "no local PTY is spawned for a remote task")
	assert.Equal(t, []models.TaskTarget{{WorkspaceID: workspaceID, Name: "fix bug", NodeID: "node-ana", NodePath: "ws/fix-bug"}}, remote.targets)
	assert.Equal(t, []models.TerminalSize{testSize}, remote.sizes)
}

// Without a remote adapter a remote task is refused the same way, and still no local PTY is spawned.
func TestOpenTaskTerminalRefusesARemoteTaskWithoutARemoteAdapter(t *testing.T) {
	t.Parallel()
	pty := &fakePty{}
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths(uuid.New()))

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
	useCase := application.NewOpenTaskTerminal(pty, remoteTaskPaths(uuid.New()))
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
	assert.Empty(t, remote.targets)
}
