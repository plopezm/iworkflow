package errors

import "errors"

// Sentinel errors of the CLI sign-in of the subscription providers. Callers test them with errors.Is.
var (
	// ErrCLINotInstalled means the vendor CLI is not on the PATH of this machine.
	ErrCLINotInstalled = errors.New("the CLI is not installed on this machine")
	// ErrLoginInProgress means a sign-in for the same CLI already runs: at most one runs per CLI.
	ErrLoginInProgress = errors.New("a sign-in is already in progress")
	// ErrLoginNotPending means no sign-in is in progress to cancel or to send a code to.
	ErrLoginNotPending = errors.New("no sign-in is in progress")
	// ErrCodeNotAccepted means the CLI is not waiting for a pasted code now.
	ErrCodeNotAccepted = errors.New("the CLI is not waiting for a code")
	// ErrSessionUnreadable means the CLI session could not be read. The CLI output is never part of the error.
	ErrSessionUnreadable = errors.New("the CLI session could not be read")
)
