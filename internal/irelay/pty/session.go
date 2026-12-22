// Package pty runs one program on a pseudo terminal for a relay task.
//
// The implementation is github.com/aymanbagabas/go-pty, the library the terminal module already uses for its shells.
// It wraps creack/pty on Linux and macOS and drives ConPTY on Windows, so one file covers every target: no per-OS
// backend to keep in step, and no second PTY dependency. The terminal module's backend is not imported because it
// lives inside that module, and internal/irelay must not depend on modules.
package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	gopty "github.com/aymanbagabas/go-pty"
)

var (
	// ErrNotStarted reports a call that needs the program running, before Start.
	ErrNotStarted error = errors.New("the program is not started")

	// ErrAlreadyStarted reports a second Start on the same session.
	ErrAlreadyStarted error = errors.New("the program is already started")

	// ErrClosed reports a Start on a session that was closed.
	ErrClosed error = errors.New("the session is closed")
)

// StartOptions describes the program a Session runs. A nil Env inherits the environment of this process.
type StartOptions struct {
	Name string
	Args []string
	Dir  string
	Env  []string
	Rows int
	Cols int
}

// Session is one program attached to a pseudo terminal. Read, Write and Resize may run while another goroutine
// waits in Wait or calls Close, which is how a session is torn down. Start runs once, before everything else.
type Session interface {
	io.ReadWriteCloser

	// Start runs the program attached to a new pseudo terminal of the given size.
	Start(opts StartOptions) error

	// Resize sets the window size the program sees.
	Resize(rows int, cols int) error

	// Wait blocks until the program exits and returns its exit code. A program killed by a signal reports -1.
	Wait() (int, error)
}

type session struct {
	mu       sync.Mutex
	console  gopty.Pty
	cmd      *gopty.Cmd
	closed   bool
	waitOnce sync.Once
	exit     *os.ProcessState
	waitErr  error
}

// NewSession returns a session that is not started yet.
func NewSession() Session {
	return &session{}
}

// Start creates the pseudo terminal, sizes it, and runs the program on it.
func (s *session) Start(opts StartOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil {
		return ErrAlreadyStarted
	}
	if s.closed {
		return ErrClosed
	}
	console, err := gopty.New()
	if err != nil {
		return fmt.Errorf("create the pseudo terminal: %w", err)
	}
	if err := console.Resize(opts.Cols, opts.Rows); err != nil {
		return releaseAfterFailure(console, fmt.Errorf("size the pseudo terminal: %w", err))
	}
	cmd := console.Command(opts.Name, opts.Args...)
	cmd.Dir = opts.Dir
	cmd.Env = opts.Env
	if err := cmd.Start(); err != nil {
		return releaseAfterFailure(console, fmt.Errorf("start %s: %w", opts.Name, err))
	}
	dropSlave(console)
	s.console = console
	s.cmd = cmd
	return nil
}

// dropSlave closes this process's copy of the terminal's slave end once the program holds its own. The output reader sees
// the end of the output only when no slave end is open, so a copy kept here would make every read wait for a close that
// never comes. Only Unix pseudo terminals have a slave file in this process; elsewhere there is nothing to drop.
func dropSlave(console gopty.Pty) {
	unixConsole, ok := console.(gopty.UnixPty)
	if !ok {
		return
	}
	_ = unixConsole.Slave().Close() //nolint:errcheck // the program holds its own copy; a failure to close ours changes nothing
}

// releaseAfterFailure closes a terminal whose start failed. The start error is the one reported; a close error is
// joined to it rather than dropped.
func releaseAfterFailure(console gopty.Pty, startErr error) error {
	if closeErr := console.Close(); closeErr != nil {
		return errors.Join(startErr, fmt.Errorf("release the pseudo terminal: %w", closeErr))
	}
	return startErr
}

// Read returns output of the program.
func (s *session) Read(p []byte) (int, error) {
	console, err := s.terminal()
	if err != nil {
		return 0, err
	}
	return console.Read(p) //nolint:wrapcheck // plain io passthrough
}

// Write sends input to the program.
func (s *session) Write(p []byte) (int, error) {
	console, err := s.terminal()
	if err != nil {
		return 0, err
	}
	return console.Write(p) //nolint:wrapcheck // plain io passthrough
}

// Resize sets the window size; the program receives the usual window-change notification.
func (s *session) Resize(rows int, cols int) error {
	console, err := s.terminal()
	if err != nil {
		return err
	}
	if err := console.Resize(cols, rows); err != nil {
		return fmt.Errorf("resize the pseudo terminal: %w", err)
	}
	return nil
}

// Wait reaps the program and returns its exit code.
func (s *session) Wait() (int, error) {
	s.mu.Lock()
	cmd := s.cmd
	s.mu.Unlock()
	if cmd == nil {
		return -1, ErrNotStarted
	}
	s.reap(cmd)
	if s.exit == nil {
		return -1, fmt.Errorf("wait for the program: %w", s.waitErr)
	}
	return s.exit.ExitCode(), nil
}

// Close stops the program if it still runs, reaps it and releases the pseudo terminal. It is safe to call more than
// once. Closing a session that never started does nothing.
func (s *session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	console, cmd := s.console, s.cmd
	s.mu.Unlock()
	if console == nil {
		return nil
	}

	var errs []error
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		errs = append(errs, fmt.Errorf("stop the program: %w", err))
	}
	// The exit of a program this session stopped is not a failure to report, so the reap result is not used here.
	s.reap(cmd)
	// Closing the console also closes the slave end that dropSlave already closed; that error is expected and not reported.
	if err := console.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		errs = append(errs, fmt.Errorf("close the pseudo terminal: %w", err))
	}
	return errors.Join(errs...)
}

// reap waits for the program exactly once. Every caller, including one that comes later, sees the same outcome.
func (s *session) reap(cmd *gopty.Cmd) {
	s.waitOnce.Do(func() {
		s.waitErr = cmd.Wait()
		s.exit = cmd.ProcessState
	})
}

func (s *session) terminal() (gopty.Pty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.console == nil {
		return nil, ErrNotStarted
	}
	return s.console, nil
}
