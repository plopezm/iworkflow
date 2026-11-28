package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// InteractiveEnvVar is one variable of the environment of an interactive program. It is a plain pair, so the
// tasks module does not depend on the terminal module's types.
type InteractiveEnvVar struct {
	Key   string
	Value string
}

// InteractiveTerminal runs an agent program in a terminal session of its own: the agent's own terminal UI, shown
// to the user instead of the chat. The composition root implements it over the terminal module, so tasks never
// imports terminal.
type InteractiveTerminal interface {
	// Spawn starts argv in cwd, with env added to the session environment, and returns the id of the new session.
	// The program runs under limits where the host supports it (Linux with systemd); the zero value means none.
	// The session is recorded for taskID until Close.
	Spawn(ctx context.Context, taskID models.TaskID, argv []string, env []InteractiveEnvVar, cwd string, limits models.ResourceLimits) (string, error)
	// Close ends the session of taskID and forgets it. Closing a task that has no session is not an error.
	Close(ctx context.Context, taskID models.TaskID) error
	// SessionOf returns the session of taskID, live or ended, until Close.
	SessionOf(taskID models.TaskID) (string, bool)
	// SetExitHandler sets the function told when the program of a session ends. exitCode is nil when the program
	// was ended by a signal or its status is unknown. It is called once per session that ends.
	SetExitHandler(handler func(taskID models.TaskID, exitCode *int32))
}
