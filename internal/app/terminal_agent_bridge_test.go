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
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	terminalmodels "iworkflow/internal/modules/terminal/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	terminalresolver "iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/resolver"
)

// fakeTerminalPty is the part of the terminal port the bridge uses. Every other method panics if called.
type fakeTerminalPty struct {
	terminaloutbound.PtyPort

	spawned  []terminaloutbound.CommandSpec
	closed   []terminalmodels.TerminalSessionID
	closeErr error
	observer terminaloutbound.ExitObserver
	nextID   uuid.UUID
	// onSpawn runs inside SpawnCommand, before it returns, with the id of the new session.
	onSpawn func(id terminalmodels.TerminalSessionID)
}

func (f *fakeTerminalPty) SpawnCommand(_ context.Context, spec terminaloutbound.CommandSpec) (terminalmodels.TerminalSession, error) {
	f.spawned = append(f.spawned, spec)
	id := terminalmodels.TerminalSessionIDFromUUID(f.nextID)
	if f.onSpawn != nil {
		f.onSpawn(id)
	}
	return terminalmodels.TerminalSession{ID: id}, nil
}

func (f *fakeTerminalPty) Close(_ context.Context, id terminalmodels.TerminalSessionID) error {
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, id)
	return nil
}

func (f *fakeTerminalPty) SetExitObserver(observer terminaloutbound.ExitObserver) {
	f.observer = observer
}

// exit simulates the program of a session ending, as the terminal port reports it.
func (f *fakeTerminalPty) exit(id terminalmodels.TerminalSessionID, code *int32) {
	f.observer(id, code)
}

type exitRecord struct {
	taskID tasksmodels.TaskID
	code   *int32
}

// bridgeFixture builds the bridge over the fake port and a resolver that knows one task, and records the exits.
type bridgeFixture struct {
	pty    *fakeTerminalPty
	bridge *terminalAgentBridge
	task   tasksmodels.TaskID
	exits  []exitRecord
	failTo error
}

func newBridgeFixture(t *testing.T) *bridgeFixture {
	t.Helper()
	task, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	fx := &bridgeFixture{task: task, pty: &fakeTerminalPty{nextID: uuid.New()}}
	workspace := uuid.New()
	resolve := terminalresolver.TaskResolver(func(_ context.Context, id uuid.UUID) (*terminalmodels.TaskTarget, error) {
		if fx.failTo != nil {
			return nil, fx.failTo
		}
		if id != task.UUID() {
			return nil, terminalerrors.ErrTaskNotFound
		}
		return &terminalmodels.TaskTarget{WorkspaceID: workspace, Name: "Arregla el login", Path: "/wt/login"}, nil
	})
	fx.bridge = newTerminalAgentBridge(fx.pty, resolve)
	fx.bridge.SetExitHandler(func(taskID tasksmodels.TaskID, code *int32) {
		fx.exits = append(fx.exits, exitRecord{taskID: taskID, code: code})
	})
	return fx
}

func int32Of(v int32) *int32 { return &v }

// sessionOf returns the terminal session of an id the bridge handed out.
func sessionOf(t *testing.T, id string) (terminalmodels.TerminalSessionID, error) {
	t.Helper()
	parsed, err := uuid.Parse(id)
	require.NoError(t, err)
	return terminalmodels.TerminalSessionIDFromUUID(parsed), nil
}

func TestBridgeImplementsTheTasksPort(t *testing.T) {
	t.Parallel()
	var _ tasksoutbound.InteractiveTerminal = newTerminalAgentBridge(&fakeTerminalPty{}, nil)
}

func TestBridgeSpawnsTheProgramUnderTheTaskWorkspaceAndRemembersItsSession(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)

	id, err := fx.bridge.Spawn(context.Background(), fx.task,
		[]string{"/bin/pi", "--continue"},
		[]tasksoutbound.InteractiveEnvVar{{Key: "GENTLE_SHELL_INTERACTIVE_HOST", Value: "1"}},
		"/wt/login", tasksmodels.ResourceLimits{})

	require.NoError(t, err)
	require.Len(t, fx.pty.spawned, 1)
	spec := fx.pty.spawned[0]
	assert.Equal(t, []string{"/bin/pi", "--continue"}, spec.Argv)
	assert.Equal(t, []terminaloutbound.EnvVar{{Key: "GENTLE_SHELL_INTERACTIVE_HOST", Value: "1"}}, spec.Env)
	assert.Equal(t, "/wt/login", spec.Cwd)
	assert.Equal(t, "Arregla el login", spec.WorkspaceName)
	assert.Equal(t, terminalAgentSize, spec.Size)
	session, ok := fx.bridge.SessionOf(fx.task)
	require.True(t, ok)
	assert.Equal(t, id, session)
}

func TestBridgeReportsTheExitOfItsSessionToTheHandler(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	id, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)

	sessionID, err := sessionOf(t, id)
	require.NoError(t, err)
	fx.pty.exit(sessionID, int32Of(3))

	require.Len(t, fx.exits, 1)
	assert.Equal(t, fx.task, fx.exits[0].taskID)
	assert.Equal(t, int32Of(3), fx.exits[0].code)
	// The ended session stays visible to the page until the task is closed.
	_, ok := fx.bridge.SessionOf(fx.task)
	assert.True(t, ok)
}

func TestBridgeIgnoresTheExitOfAUnknownSession(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)

	fx.pty.exit(terminalmodels.TerminalSessionIDFromUUID(uuid.New()), nil)

	assert.Empty(t, fx.exits)
}

func TestBridgeCloseEndsTheSessionAndForgetsItsExit(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	id, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)
	sessionID, err := sessionOf(t, id)
	require.NoError(t, err)

	require.NoError(t, fx.bridge.Close(context.Background(), fx.task))

	assert.Equal(t, []terminalmodels.TerminalSessionID{sessionID}, fx.pty.closed)
	_, ok := fx.bridge.SessionOf(fx.task)
	assert.False(t, ok)
	fx.pty.exit(sessionID, nil)
	assert.Empty(t, fx.exits, "a closed session reports nothing")
}

func TestBridgeCloseOfASessionTheTerminalNoLongerHasForgetsIt(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)
	fx.pty.closeErr = terminalerrors.ErrSessionNotFound

	require.NoError(t, fx.bridge.Close(context.Background(), fx.task))
	_, ok := fx.bridge.SessionOf(fx.task)
	assert.False(t, ok)
}

func TestBridgeCloseKeepsTheSessionWhenTheTerminalFails(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)
	fx.pty.closeErr = errors.New("kill failed")

	require.Error(t, fx.bridge.Close(context.Background(), fx.task))
	_, ok := fx.bridge.SessionOf(fx.task)
	assert.True(t, ok, "the session is still ours to close again")
}

func TestBridgeCloseOfATaskWithoutASessionIsANoOp(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)

	require.NoError(t, fx.bridge.Close(context.Background(), fx.task))
	assert.Empty(t, fx.pty.closed)
}

func TestBridgeSpawnFailsWhenTheTaskIsUnknown(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	fx.failTo = terminalerrors.ErrTaskNotFound

	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})

	require.ErrorIs(t, err, terminalerrors.ErrTaskNotFound)
	assert.Empty(t, fx.pty.spawned)
}

func TestBridgeRespawnMakesTheOldSessionExitSilent(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	first, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)
	oldSession, err := sessionOf(t, first)
	require.NoError(t, err)
	fx.pty.nextID = uuid.New()
	_, err = fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi", "--continue"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)

	fx.pty.exit(oldSession, int32Of(1))

	assert.Empty(t, fx.exits, "the exit of a replaced session must not end the new launch")
}

func TestBridgeRespawnClosesTheReplacedSession(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	first, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
	require.NoError(t, err)
	oldSession, err := sessionOf(t, first)
	require.NoError(t, err)
	fx.pty.nextID = uuid.New()

	_, err = fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi", "--continue"}, nil, "/wt/login", tasksmodels.ResourceLimits{})

	require.NoError(t, err)
	assert.Equal(t, []terminalmodels.TerminalSessionID{oldSession}, fx.pty.closed, "the ended session must not pile up in the terminal module")
}

func TestBridgeDeliversAnExitThatArrivesBeforeSpawnReturns(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	fx.pty.onSpawn = func(id terminalmodels.TerminalSessionID) { fx.pty.exit(id, int32Of(7)) }

	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})

	require.NoError(t, err)
	require.Len(t, fx.exits, 1)
	assert.Equal(t, fx.task, fx.exits[0].taskID)
	assert.Equal(t, int32Of(7), fx.exits[0].code)
	assert.Empty(t, fx.bridge.early, "claimed exits are not kept")
}

func TestBridgeDoesNotKeepTheExitsOfUnknownSessionsOutsideASpawn(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)

	fx.pty.exit(terminalmodels.TerminalSessionIDFromUUID(uuid.New()), int32Of(0))

	assert.Empty(t, fx.bridge.early)
}

func TestBridgeSpawnsOfDifferentTasksDoNotWaitForEachOther(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	other, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	// While the first spawn is inside the port, a second call for the bridge must still get through its lock.
	entered := make(chan struct{})
	release := make(chan struct{})
	fx.pty.onSpawn = func(terminalmodels.TerminalSessionID) {
		close(entered)
		<-release
	}
	done := make(chan error, 1)
	go func() {
		_, spawnErr := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})
		done <- spawnErr
	}()
	<-entered

	_, ok := fx.bridge.SessionOf(other)
	close(release)

	assert.False(t, ok)
	require.NoError(t, <-done)
}

func TestBridgeTurnsTheLimitsIntoSystemdProperties(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)
	memory, cpu := uint32(512), uint32(150)

	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login",
		tasksmodels.ResourceLimits{MemoryMB: &memory, CPUPercent: &cpu})

	require.NoError(t, err)
	require.Len(t, fx.pty.spawned, 1)
	assert.Equal(t, []string{"MemoryMax=512M", "CPUQuota=150%"}, fx.pty.spawned[0].SystemdProperties)
}

func TestBridgeWithoutLimitsSendsNoProperties(t *testing.T) {
	t.Parallel()
	fx := newBridgeFixture(t)

	_, err := fx.bridge.Spawn(context.Background(), fx.task, []string{"/bin/pi"}, nil, "/wt/login", tasksmodels.ResourceLimits{})

	require.NoError(t, err)
	assert.Empty(t, fx.pty.spawned[0].SystemdProperties)
}
