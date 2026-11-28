package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	terminalmodels "iworkflow/internal/modules/terminal/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	terminalresolver "iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/resolver"
)

// terminalAgentSize is the initial size of an agent's terminal; the page resizes it to its window afterwards. It is the size
// the terminal module gives the sessions it opens from the terminals screen.
var terminalAgentSize = terminalmodels.TerminalSize{Cols: 80, Rows: 24}

// terminalAgentBridge runs the agents of the terminal view mode in sessions of the terminal module. It implements the
// tasks port InteractiveTerminal, so the tasks module never imports the terminal module. It keeps the session of each
// task until the task is closed, so the page can show the session after the program ended.
type terminalAgentBridge struct {
	pty     terminaloutbound.PtyPort
	resolve terminalresolver.TaskResolver

	// mu guards the fields below. It is never held across a spawn, so launches of different tasks run in parallel.
	mu       sync.Mutex
	sessions map[tasksmodels.TaskID]terminalmodels.TerminalSessionID
	tasks    map[terminalmodels.TerminalSessionID]tasksmodels.TaskID
	handler  func(taskID tasksmodels.TaskID, exitCode *int32)
	// spawning counts the spawns in flight. A program can end before its Spawn registers the session, so while a
	// spawn is in flight the exits of unknown sessions are kept in early; the spawn that registers the session claims
	// its exit, and the map is emptied when the last spawn returns, so it never keeps the sessions of other modules.
	spawning int
	early    map[terminalmodels.TerminalSessionID]*int32
}

var _ tasksoutbound.InteractiveTerminal = (*terminalAgentBridge)(nil)

// errTerminalNotReady reports a launch before the terminal module was attached to the bridge.
var errTerminalNotReady error = errors.New("el módulo de terminales todavía no está listo")

// newDetachedTerminalAgentBridge builds the bridge before the terminal module exists: the tasks module is built first and
// needs the port, while the terminal module needs the tasks. attach connects them once both exist.
func newDetachedTerminalAgentBridge() *terminalAgentBridge {
	return &terminalAgentBridge{
		sessions: make(map[tasksmodels.TaskID]terminalmodels.TerminalSessionID),
		tasks:    make(map[terminalmodels.TerminalSessionID]tasksmodels.TaskID),
		early:    make(map[terminalmodels.TerminalSessionID]*int32),
	}
}

// newTerminalAgentBridge builds the bridge over the terminal port and registers its exit observer on it. The resolver
// gives the workspace and the title of a task, as the terminal of a task does.
func newTerminalAgentBridge(pty terminaloutbound.PtyPort, resolve terminalresolver.TaskResolver) *terminalAgentBridge {
	bridge := newDetachedTerminalAgentBridge()
	bridge.attach(pty, resolve)
	return bridge
}

// attach connects the bridge to the terminal port and registers its exit observer on it.
func (b *terminalAgentBridge) attach(pty terminaloutbound.PtyPort, resolve terminalresolver.TaskResolver) {
	b.mu.Lock()
	b.pty = pty
	b.resolve = resolve
	b.mu.Unlock()
	if observing, ok := pty.(terminaloutbound.ExitObserving); ok {
		observing.SetExitObserver(b.sessionExited)
	}
}

// ready returns the connected port and resolver, or errTerminalNotReady before attach.
func (b *terminalAgentBridge) ready() (terminaloutbound.PtyPort, terminalresolver.TaskResolver, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pty == nil || b.resolve == nil {
		return nil, nil, errTerminalNotReady
	}
	return b.pty, b.resolve, nil
}

// Spawn starts argv in cwd as a new session of the task, under the task's workspace, and returns the id of the session.
func (b *terminalAgentBridge) Spawn(ctx context.Context, taskID tasksmodels.TaskID, argv []string, env []tasksoutbound.InteractiveEnvVar, cwd string, limits tasksmodels.ResourceLimits) (string, error) {
	pty, resolve, err := b.ready()
	if err != nil {
		return "", err
	}
	target, err := resolve(ctx, taskID.UUID())
	if err != nil {
		return "", err //nolint:wrapcheck // the resolver returns the domain errors of the terminal module, shown as they are
	}
	spec := terminaloutbound.CommandSpec{
		WorkspaceID:       target.WorkspaceID,
		WorkspaceName:     target.Name,
		Argv:              append([]string(nil), argv...),
		Env:               toTerminalEnv(env),
		Cwd:               cwd,
		SystemdProperties: limits.SystemdProperties(),
		Size:              terminalAgentSize,
	}
	b.mu.Lock()
	b.spawning++
	b.mu.Unlock()
	session, err := pty.SpawnCommand(ctx, spec)

	b.mu.Lock()
	b.spawning--
	if err != nil {
		b.releaseEarlyLocked()
		b.mu.Unlock()
		return "", err //nolint:wrapcheck // the port returns domain errors, shown as they are
	}
	// A session the task had before is no longer its: its late exit must not end the new launch.
	previous, hadPrevious := b.sessions[taskID]
	if hadPrevious {
		delete(b.tasks, previous)
	}
	b.sessions[taskID] = session.ID
	b.tasks[session.ID] = taskID
	exitCode, exited := b.early[session.ID]
	delete(b.early, session.ID)
	b.releaseEarlyLocked()
	handler := b.handler
	b.mu.Unlock()

	if hadPrevious {
		// The terminal module keeps an ended session until it is closed; the task no longer shows this one.
		if closeErr := pty.Close(context.WithoutCancel(ctx), previous); closeErr != nil && !errors.Is(closeErr, terminalerrors.ErrSessionNotFound) {
			slog.Warn("could not close the replaced terminal session", "task", taskID.String(), "error", closeErr)
		}
	}
	if exited && handler != nil {
		handler(taskID, exitCode)
	}
	return session.ID.String(), nil
}

// releaseEarlyLocked forgets the early exits once no spawn is in flight. The caller holds mu.
func (b *terminalAgentBridge) releaseEarlyLocked() {
	if b.spawning == 0 {
		clear(b.early)
	}
}

// Close ends the session of the task and forgets it. A session the terminal module no longer has is already closed.
func (b *terminalAgentBridge) Close(ctx context.Context, taskID tasksmodels.TaskID) error {
	b.mu.Lock()
	id, known := b.sessions[taskID]
	b.mu.Unlock()
	if !known {
		return nil
	}
	pty, _, err := b.ready()
	if err != nil {
		return err
	}
	err = pty.Close(ctx, id)
	if err != nil && !errors.Is(err, terminalerrors.ErrSessionNotFound) {
		return err //nolint:wrapcheck // the port returns domain errors, shown as they are
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.sessions, taskID)
	delete(b.tasks, id)
	return nil
}

// SessionOf returns the session of the task, live or ended, until Close.
func (b *terminalAgentBridge) SessionOf(taskID tasksmodels.TaskID) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id, ok := b.sessions[taskID]
	if !ok {
		return "", false
	}
	return id.String(), true
}

// SetExitHandler sets the function told when the program of a session ends.
func (b *terminalAgentBridge) SetExitHandler(handler func(taskID tasksmodels.TaskID, exitCode *int32)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handler = handler
}

// sessionExited is the terminal module's exit observer. It runs on the reaper goroutine of the session, so it only looks
// the task up and hands the end over; the handler is called outside the lock.
func (b *terminalAgentBridge) sessionExited(id terminalmodels.TerminalSessionID, exitCode *int32) {
	b.mu.Lock()
	taskID, known := b.tasks[id]
	if !known && b.spawning > 0 {
		b.early[id] = exitCode
	}
	handler := b.handler
	b.mu.Unlock()
	if known && handler != nil {
		handler(taskID, exitCode)
	}
}

// toTerminalEnv converts the environment pairs of the tasks port into the ones of the terminal module.
func toTerminalEnv(env []tasksoutbound.InteractiveEnvVar) []terminaloutbound.EnvVar {
	out := make([]terminaloutbound.EnvVar, 0, len(env))
	for _, entry := range env {
		out = append(out, terminaloutbound.EnvVar{Key: entry.Key, Value: entry.Value})
	}
	return out
}
