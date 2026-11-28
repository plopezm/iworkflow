// Package outbound holds the ports the terminal module needs from infrastructure and from other
// modules. The use cases depend on these interfaces, never on their implementations.
package outbound

import (
	"context"

	"github.com/google/uuid"

	"iworkflow/internal/modules/terminal/domain/models"
)

// EnvVar is one environment variable of a command. It is a plain pair, so the domain does not depend on
// the infrastructure environment package.
type EnvVar struct {
	Key   string
	Value string
}

// CommandSpec describes a program to run in a new session instead of the login shell.
type CommandSpec struct {
	// WorkspaceID, WorkspaceName and WorkspaceColor are the session metadata, as in Spawn.
	WorkspaceID    uuid.UUID
	WorkspaceName  string
	WorkspaceColor string
	// Argv is the program and its arguments. Argv[0] is resolved through the user's login shell.
	Argv []string
	// Env is added to the session environment and wins over it.
	Env []EnvVar
	// Cwd is the working directory of the program.
	Cwd string
	// Size is the initial window size.
	Size models.TerminalSize
	// SystemdProperties are `systemd-run -p` properties (for example MemoryMax=512M). When set and the host runs
	// systemd, the program runs in a user scope with them; otherwise they are ignored.
	SystemdProperties []string
}

// ExitObserver receives the end of a session. exitCode is nil when the program was ended by a signal
// or its status is unknown. It runs on the goroutine that reaps the program, so it must not block.
type ExitObserver func(id models.TerminalSessionID, exitCode *int32)

// ExitObserving is implemented by adapters that report when their sessions end. The observer is optional:
// it is called once per session, and only for sessions that end after it was set.
type ExitObserving interface {
	SetExitObserver(observer ExitObserver)
}

// PtyPort manages the pseudo-terminal sessions.
type PtyPort interface {
	// Spawn starts a persistent session in cwd. The registry keeps workspaceID, workspaceName and
	// workspaceColor (empty for none) as metadata and assigns the id, the creation time and the status.
	Spawn(ctx context.Context, workspaceID uuid.UUID, workspaceName string, workspaceColor string, cwd string, size models.TerminalSize) (models.TerminalSession, error)
	// SpawnCommand starts spec.Argv in a new session, with spec.Env and spec.Cwd, and registers it like Spawn.
	SpawnCommand(ctx context.Context, spec CommandSpec) (models.TerminalSession, error)
	// List returns every session in the registry, including exited ones.
	List(ctx context.Context) ([]models.TerminalSession, error)
	// Attach returns the scrollback and the live output. It may be called several times per session.
	Attach(ctx context.Context, id models.TerminalSessionID) (models.TerminalAttachment, error)
	Write(ctx context.Context, id models.TerminalSessionID, data []byte) error
	Resize(ctx context.Context, id models.TerminalSessionID, size models.TerminalSize) error
	// Close kills the session's processes and removes it from the registry.
	Close(ctx context.Context, id models.TerminalSessionID) error
}
