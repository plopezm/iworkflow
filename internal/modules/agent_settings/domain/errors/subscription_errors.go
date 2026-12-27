package errors

import "errors"

// Errors of the CLI sign-in of an agent runtime. The adapters wrap them, and the callers match them with errors.Is.
var (
	// ErrNotSubscription means the runtime does not sign in through a CLI, so it has no session to show.
	ErrNotSubscription = errors.New("el agente no tiene inicio de sesión por CLI")
	// ErrCLINotInstalled means the executable of the CLI is not on this machine.
	ErrCLINotInstalled = errors.New("la CLI no está instalada")
	// ErrSessionUnreadable means the status answer of the CLI cannot be read.
	ErrSessionUnreadable = errors.New("no se pudo leer el estado de la sesión")
	// ErrLoginInProgress means a sign-in of the same CLI already runs.
	ErrLoginInProgress = errors.New("ya hay un inicio de sesión en curso")
	// ErrLoginNotPending means no sign-in of the runtime is in progress.
	ErrLoginNotPending = errors.New("no hay un inicio de sesión en curso")
	// ErrCodeNotAccepted means the CLI does not wait for a pasted code now.
	ErrCodeNotAccepted = errors.New("la CLI no espera un código ahora")
)
