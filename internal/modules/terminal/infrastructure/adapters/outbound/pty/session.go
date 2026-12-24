package pty

import (
	"context"
	"errors"
	"os"
	"sync"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
)

var (
	// errSessionEnded is the message of writes and resizes sent to a shell that already exited.
	errSessionEnded error = errors.New("la sesión de terminal ya terminó")
	// errStopTimeout reports a session whose shell or reader did not finish before the caller gave up.
	errStopTimeout error = errors.New("la sesión no terminó a tiempo")
)

// exitReporter is implemented by a backend whose exit code is not a process state, such as a program that runs on another
// PC. The reaper prefers it to the state wait returns.
type exitReporter interface {
	exitCode() *int32
}

// session is one live shell with its PTY. The registry owns it and stops it exactly once.
type session struct {
	meta     models.TerminalSession
	shell    backend
	output   *sharedOutput
	writeMu  sync.Mutex
	stopMu   sync.Once
	lastSize models.TerminalSize
	// reaped is closed by the reaper once the shell has been waited for; exitCode is set before that.
	reaped   chan struct{}
	exitCode *int32
	// leftovers is whether processes of the shell's session were still alive when it was reaped. It is set
	// before reaped is closed. Only then has Close anything to sweep: once the session is empty its pid can
	// belong to an unrelated process.
	leftovers bool
	// reaperDone is closed when the reaper goroutine returns, after it has reported the exit.
	reaperDone chan struct{}
	// pumped is closed when the reader has finished.
	pumped chan struct{}
}

func newSession(meta models.TerminalSession, shell backend, output *sharedOutput) *session {
	return &session{
		meta:       meta,
		shell:      shell,
		output:     output,
		reaped:     make(chan struct{}),
		reaperDone: make(chan struct{}),
		pumped:     make(chan struct{}),
	}
}

// hasExited reports whether the reaper has waited for the shell.
func (s *session) hasExited() bool {
	select {
	case <-s.reaped:
		return true
	default:
		return false
	}
}

// isRunning reports whether the session still has a live shell: false once the shell has been reaped,
// or once its output has ended.
func (s *session) isRunning() bool {
	return !s.hasExited() && s.output.isRunning()
}

// snapshot returns the metadata with the status that the shell has now.
func (s *session) snapshot() models.TerminalSession {
	snapshot := s.meta
	if s.isRunning() {
		snapshot.Status = models.TerminalStatusRunning
	} else {
		snapshot.Status = models.TerminalStatusExited
	}
	return snapshot
}

// ensureRunning fails with a clear error once the shell has ended; the session stays listed until it is closed.
func (s *session) ensureRunning() error {
	if !s.isRunning() {
		return terminalerrors.Pty(errSessionEnded) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	return nil
}

// write sends bytes to the shell and flushes them. The PTY is unbuffered, so the write is the flush.
func (s *session) write(data []byte) error {
	if err := s.ensureRunning(); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.shell.Write(data); err != nil {
		return terminalerrors.Pty(err) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	return nil
}

// resize updates the window size of the PTY, which delivers SIGWINCH to the shell.
func (s *session) resize(size models.TerminalSize) error {
	if err := s.ensureRunning(); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	// If size is unchanged, nudge the dimensions by 1 row to force the kernel and TUI
	// applications (like pi) to detect a window size change and repaint the full screen.
	if s.lastSize == size && size.Rows > 1 {
		nudged := size
		nudged.Rows--
		_ = s.shell.setSize(nudged) // best effort: only forces a repaint
	}

	if err := s.shell.setSize(size); err != nil {
		return terminalerrors.Pty(err) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
	s.lastSize = size
	return nil
}

// reap waits for the shell exactly once, stores its exit code and then reports it through notify. The
// reaper is the only caller of shell.wait. It owns the session's wait: it returns as soon as the shell is
// gone, and it is the goroutine that reaperDone reports on.
func (s *session) reap(notify func(exitCode *int32)) {
	defer close(s.reaperDone)
	// The state carries the outcome; the error only restates the exit status or a failed wait.
	state, _ := s.shell.wait()
	s.exitCode = exitCodeOf(state)
	if reporter, ok := s.shell.(exitReporter); ok {
		s.exitCode = reporter.exitCode()
	}
	// A backend without a process (pid 0, a stream from another PC) has no session to sweep. Pid 0 must never reach the
	// process-tree helpers, which would signal this process's own group.
	s.leftovers = s.shell.pid() > 0 && hasSessionMembers(s.shell.pid())
	close(s.reaped)
	if notify != nil {
		notify(s.exitCode)
	}
}

// exitCodeOf returns the exit code of a shell that ended by itself. It is nil when the shell was ended by a
// signal, or when the state is unknown.
func exitCodeOf(state *os.ProcessState) *int32 {
	if state == nil {
		return nil
	}
	code := state.ExitCode()
	if code < 0 {
		return nil
	}
	exitCode := int32(code)
	return &exitCode
}

// terminate kills the shell, its jobs and every process that left the session, and releases the PTY. It
// does not wait: call waitReaped or waitStopped to know when the shell has been reaped. A live shell is
// killed with its whole tree before the shell itself, so the processes cannot escape to init. A reaped
// shell is only swept by its session, and only when it left processes behind, because its pid may already belong to another process.
func (s *session) terminate() {
	s.stopMu.Do(func() {
		if s.hasExited() {
			if s.leftovers {
				killSession(s.shell.pid())
			}
		} else {
			if pid := s.shell.pid(); pid > 0 {
				killProcessTree(pid)
			}
			// Process.Kill fails only when the shell is already gone; that is the state we want.
			_ = s.shell.kill()
		}
		// Closing the master ends the reader with EIO and releases the terminal.
		_ = s.shell.Close()
	})
}

// waitReaped blocks until the shell has been reaped, or until ctx is done. This is the guarantee that
// no child is left behind. It does not wait for the reader: the reader ends when the last process that
// holds the terminal exits, which may be after a process that escaped the kill.
func (s *session) waitReaped(ctx context.Context) error {
	return waitFor(ctx, s.reaped)
}

// waitStopped blocks until the shell is reaped, the reaper has returned and the reader has finished, or
// until ctx is done.
func (s *session) waitStopped(ctx context.Context) error {
	if err := waitFor(ctx, s.reaperDone); err != nil {
		return err
	}
	return waitFor(ctx, s.pumped)
}

// waitFor blocks until done is closed or ctx is done, whichever comes first.
func waitFor(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return terminalerrors.Pty(errStopTimeout) //nolint:wrapcheck // domain error constructor; the text is the user-facing message
	}
}
