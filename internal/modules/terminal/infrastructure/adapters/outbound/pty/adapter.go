package pty

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/core/env"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
	outbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
)

// errShutdown reports a spawn attempted after Shutdown.
var errShutdown error = errors.New("el registro de terminales está cerrado")

// errEmptyCommand reports a command spawn without a program.
var errEmptyCommand error = errors.New("el comando no tiene programa")

// Adapter implements outbound.PtyPort. The registry is guarded by one mutex; each session has its
// own write lock, so a slow write never blocks the other sessions.
type Adapter struct {
	// shell is the fixed shell. Empty means the chosen shell, then $SHELL, with the platform fallback.
	shell string
	// source reads the shell the user chose in the settings each time a terminal opens. May be nil.
	source   ShellSource
	mu       sync.Mutex
	sessions map[models.TerminalSessionID]*session
	closed   bool
	// observer is told when a session's program ends. May be nil.
	observer outbound.ExitObserver
}

// ShellSource returns the shell path the user chose for new terminals; empty means no choice.
type ShellSource func(ctx context.Context) string

// NewAdapter builds the adapter. An empty shell means the one the source returns, then $SHELL (sh when
// unset; PowerShell on Windows). The source may be nil.
func NewAdapter(shell string, source ShellSource) *Adapter {
	return &Adapter{shell: shell, source: source, sessions: make(map[models.TerminalSessionID]*session)}
}

// Spawn starts a login shell in a new PTY and registers the session.
func (a *Adapter) Spawn(ctx context.Context, workspaceID uuid.UUID, workspaceName string, workspaceColor string, cwd string, size models.TerminalSize) (models.TerminalSession, error) {
	flavor := env.NativeFlavor()
	shell := a.shell
	if shell == "" && a.source != nil {
		shell = a.source(ctx)
	}
	if shell == "" {
		shell = flavor.SelectShell(os.Getenv("SHELL"))
	}
	cmd := shellCommand(flavor, shell, cwd, parentVars())
	meta := models.TerminalSession{
		WorkspaceID:    workspaceID,
		WorkspaceName:  workspaceName,
		WorkspaceColor: workspaceColor,
	}
	return a.spawnWith(cmd, meta, size)
}

// SpawnCommand starts spec.Argv in a new PTY through the user's login shell, so the program is found on
// the same PATH as in a terminal. The session environment is spec.Env on top of the login environment.
func (a *Adapter) SpawnCommand(_ context.Context, spec outbound.CommandSpec) (models.TerminalSession, error) {
	if len(spec.Argv) == 0 {
		return models.TerminalSession{}, terminalerrors.Pty(errEmptyCommand) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	cmd := commandFor(spec.Argv, spec.Env, spec.Cwd, spec.SystemdProperties)
	meta := models.TerminalSession{
		WorkspaceID:    spec.WorkspaceID,
		WorkspaceName:  spec.WorkspaceName,
		WorkspaceColor: spec.WorkspaceColor,
	}
	return a.spawnWith(cmd, meta, spec.Size)
}

// SetExitObserver sets the observer told when a session's program ends. It is called once per session and
// only for sessions that end after it was set. Passing nil removes it.
func (a *Adapter) SetExitObserver(observer outbound.ExitObserver) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.observer = observer
}

// spawnWith starts cmd in a new PTY of the given size and registers it under the metadata of meta. It is
// the one path that starts a PTY, the output pump and the reaper, so every session gets them alike.
func (a *Adapter) spawnWith(cmd *exec.Cmd, meta models.TerminalSession, size models.TerminalSize) (models.TerminalSession, error) {
	if a.isClosed() {
		return models.TerminalSession{}, terminalerrors.Pty(errShutdown) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	master, err := startBackend(cmd, size)
	if err != nil {
		return models.TerminalSession{}, terminalerrors.Pty(err) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	return a.register(meta, master)
}

// AdoptRemote registers a program that runs on another PC, as a local session: its output is read from stream until it
// ends, its input and window size go to it, and its exit is reported to the observer like a local shell's. The registry
// owns the stream from then on; it is closed when the session is closed or refused.
func (a *Adapter) AdoptRemote(meta models.TerminalSession, stream RemoteStream) (models.TerminalSession, error) {
	if a.isClosed() {
		_ = stream.Close()
		return models.TerminalSession{}, terminalerrors.Pty(errShutdown) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	return a.register(meta, newRemoteBackend(stream))
}

// register gives the started shell an id and a session, starts its output pump and its reaper, and adds it to the
// registry. It is the one path every session takes after its program started, so the local and the remote sessions share
// the output, the input, the resize, the close and the exit report.
func (a *Adapter) register(meta models.TerminalSession, shell backend) (models.TerminalSession, error) {
	meta.ID = models.NewTerminalSessionID()
	meta.CreatedAt = time.Now().UTC()
	meta.Status = models.TerminalStatusRunning
	output := newSharedOutput()
	current := newSession(meta, shell, output)
	// Each goroutine below ends on its own: the pump at the reader's EOF, the reaper once the shell is waited for.
	go func() {
		defer close(current.pumped)
		pump(shell, output)
	}()
	go current.reap(func(exitCode *int32) { a.notifyExit(meta.ID, exitCode) })

	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		current.terminate()
		return models.TerminalSession{}, terminalerrors.Pty(errShutdown) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	a.sessions[meta.ID] = current
	a.mu.Unlock()
	return current.snapshot(), nil
}

// isClosed reports whether Shutdown has been called.
func (a *Adapter) isClosed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

// notifyExit hands the end of a session to the observer, if one is set. It runs on the reaper goroutine.
func (a *Adapter) notifyExit(id models.TerminalSessionID, exitCode *int32) {
	a.mu.Lock()
	observer := a.observer
	a.mu.Unlock()
	if observer != nil {
		observer(id, exitCode)
	}
}

// List returns every registered session, in no particular order (the use case sorts them).
func (a *Adapter) List(_ context.Context) ([]models.TerminalSession, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	sessions := make([]models.TerminalSession, 0, len(a.sessions))
	for _, current := range a.sessions {
		sessions = append(sessions, current.snapshot())
	}
	return sessions, nil
}

// Attach returns the scrollback and a live channel for the session. An exited session yields its
// scrollback and a channel that is already closed.
func (a *Adapter) Attach(_ context.Context, id models.TerminalSessionID) (models.TerminalAttachment, error) {
	current, err := a.lookup(id)
	if err != nil {
		return models.TerminalAttachment{}, err
	}
	scrollback, output, detach := current.output.subscribe()
	return models.NewTerminalAttachment(scrollback, output, detach), nil
}

// Write sends input to a running session.
func (a *Adapter) Write(_ context.Context, id models.TerminalSessionID, data []byte) error {
	current, err := a.lookup(id)
	if err != nil {
		return err
	}
	return current.write(data)
}

// Resize changes the window size of a running session.
func (a *Adapter) Resize(_ context.Context, id models.TerminalSessionID, size models.TerminalSize) error {
	current, err := a.lookup(id)
	if err != nil {
		return err
	}
	return current.resize(size)
}

// Close removes the session, kills its processes and waits (until ctx is done) for the shell to be
// reaped. The session is removed even when the wait fails, so it cannot be used again.
func (a *Adapter) Close(ctx context.Context, id models.TerminalSessionID) error {
	a.mu.Lock()
	current, ok := a.sessions[id]
	if ok {
		delete(a.sessions, id)
	}
	a.mu.Unlock()
	if !ok {
		return terminalerrors.ErrSessionNotFound
	}
	current.terminate()
	return current.waitReaped(ctx)
}

// Shutdown kills every session and waits for all of them to stop. Later spawns fail. The composition
// root calls it when the server stops, so no shell outlives the process.
func (a *Adapter) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	a.closed = true
	sessions := slices.Collect(maps.Values(a.sessions))
	clear(a.sessions)
	a.mu.Unlock()
	for _, current := range sessions {
		current.terminate()
	}
	var errs []error
	for _, current := range sessions {
		if err := current.waitStopped(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// lookup returns the registered session or ErrSessionNotFound.
func (a *Adapter) lookup(id models.TerminalSessionID) (*session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, ok := a.sessions[id]
	if !ok {
		return nil, terminalerrors.ErrSessionNotFound
	}
	return current, nil
}
