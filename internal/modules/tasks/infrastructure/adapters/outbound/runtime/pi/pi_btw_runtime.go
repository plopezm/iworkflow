//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package pi

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime"
)

const (
	// btwWaitDelay bounds how long the stdout of a fork may stay open after it exited, so a process that outlived it
	// cannot hold the answer.
	btwWaitDelay = 2 * time.Second
	// btwCancelled is the message of an answer cut short by its context.
	btwCancelled = "cancelled"
	// btwNoAnswer is the message of a fork that ended without any text.
	btwNoAnswer = "el fork terminó sin respuesta"
	// btwTempPrefix names the temporary session folder of a fork.
	btwTempPrefix = "iwf-btw-pi-"
	// btwStreamMaxLineBytes bounds one line of the answer of a fork. A longer line fails the question; it is not buffered.
	btwStreamMaxLineBytes = 16 << 20
	// btwLineTooLong is the message of an answer with a line over btwStreamMaxLineBytes.
	btwLineTooLong = "una línea de la respuesta del fork supera el límite"
)

// BtwRuntimeAdapter answers the btw questions of one pi program (gentle-shell or pi) by forking the session of the task.
// Each question is one process: `pi --fork <session file>` into a temporary session folder, read-only, with the question
// on stdin. The process group of the fork is killed when the question is cancelled, and the folder is removed afterwards.
type BtwRuntimeAdapter struct {
	program string
	config  BtwConfig
	// hostEnv is the environment the launcher inherits, the one ProcessRuntime gives the agents. Injected so tests control it.
	hostEnv func() []env.Var
}

var _ outbound.BtwRuntime = (*BtwRuntimeAdapter)(nil)

// NewBtwRuntimeAdapter returns the btw adapter of program, which is pi or gentle-shell in RPC mode.
func NewBtwRuntimeAdapter(program string, config BtwConfig) *BtwRuntimeAdapter {
	return &BtwRuntimeAdapter{program: program, config: config, hostEnv: runtime.HostEnvironment}
}

// Ask forks the session file of the task in cwd and sends it question; the answer streams to sink. Once the fork has
// started, every outcome (answer, failure or cancellation) ends with exactly one terminal event, which is the last one,
// and Ask returns nil. Ask returns an error only when no fork was started: the folder or the session is missing, or
// the launch failed. A session file that does not exist yet returns werrors.ErrBtwNotRunnable before pi runs: pi writes its
// file only after the first message, so the caller keeps the session and a later question forks it. A task with no session
// file has nothing to fork either (ErrBtwNotRunnable): pi does not list the sessions of a folder, so the latest one cannot
// be found.
func (a *BtwRuntimeAdapter) Ask(ctx context.Context, _ models.TaskID, cwd string, sessionFile string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	if cwd == "" || sessionFile == "" || !filepath.IsAbs(sessionFile) {
		return werrors.ErrBtwNotRunnable
	}
	if _, err := os.Stat(sessionFile); errors.Is(err, fs.ErrNotExist) {
		return werrors.ErrBtwNotRunnable
	} else if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo leer la sesión de %s: %v", a.program, err))
	}
	provider, err := sessionProvider(sessionFile)
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo leer la sesión de %s: %v", a.program, err))
	}
	sessionDir, err := os.MkdirTemp("", btwTempPrefix)
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo crear la carpeta de sesión del fork: %v", err))
	}
	defer removeSessionDir(sessionDir)
	return a.run(ctx, cwd, btwArgs(sessionFile, sessionDir, btwExtensions(a.config, provider)), question, sink)
}

// run launches the fork through the login shell, as ProcessRuntime launches the agents, and streams its answer.
func (a *BtwRuntimeAdapter) run(ctx context.Context, cwd string, args []string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	invocation := env.LoginShellInvocation(a.program, args, a.hostEnv())
	cmd := exec.Command(invocation.Shell, invocation.Args...) //nolint:noctx // ctx is honoured by the watcher, which kills the group
	cmd.Env = env.Strings(invocation.Env)
	cmd.Dir = cwd
	// The question is the whole of stdin: exec closes it after the copy, so the fork reads it to its end and starts.
	cmd.Stdin = strings.NewReader(question.String())
	startForkGroup(cmd)
	// The stream is an os.Pipe owned here, so its reader can be released after the wait delay if a process that outlived
	// the fork still holds the write end.
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	stderr := &btwStderr{}
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderr
	cmd.WaitDelay = btwWaitDelay
	if err := cmd.Start(); err != nil {
		closeQuietly(stdout)
		closeQuietly(stdoutWriter)
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	// Only the fork and what it started hold the write end now, so the end of the stream is the end of its output.
	closeQuietly(stdoutWriter)
	return runFork(ctx, cmd, stdout, stderr, sink)
}

// runFork reads the answer of a started fork and emits its terminal event last. The reader runs in its own goroutine,
// which is joined before the terminal event is decided, so the deltas reach sink in order and before it. A watcher kills
// the fork's group when ctx is cancelled, and stops before the fork is reaped.
func runFork(ctx context.Context, cmd *exec.Cmd, stdout *os.File, stderr *btwStderr, sink func(models.BtwEvent)) error {
	guard := &forkGuard{kill: func() error { return killForkGroup(cmd) }}
	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			if err := guard.signal(); err != nil {
				slog.Warn("no se pudo matar el fork de pi para /btw", "error", err)
			}
		case <-stop:
		}
	}()

	parser := newBtwParser()
	readDone := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64<<10), btwStreamMaxLineBytes)
		for scanner.Scan() {
			for _, event := range parser.feed(scanner.Text()) {
				sink(event)
			}
		}
		err := scanner.Err()
		if err != nil {
			// The scan stopped at a line over the limit, but the fork keeps writing. Its output is drained, so it never blocks on a
			// full pipe and exits; the question fails once it has.
			if _, drainErr := io.Copy(io.Discard, stdout); drainErr != nil {
				slog.Debug("vaciar la salida del fork de pi tras una línea demasiado larga", "error", drainErr)
			}
		}
		readDone <- err
	}()

	var readErr, waitErr error
	if probeForkExit(cmd.Process.Pid) {
		// The fork exited and is not reaped yet, so its pid and group id are still reserved. What it left in its group is
		// killed before the reap, which releases a stdout those processes hold. A normal exit gets the same cleanup as a cancel.
		close(stop)
		<-watcherDone
		if err := guard.signal(); err != nil {
			slog.Warn("no se pudo matar los procesos que dejó el fork de pi para /btw", "error", err)
		}
		readErr = awaitReader(btwWaitDelay, readDone, stdout)
		guard.markReaped()
		waitErr = cmd.Wait()
	} else {
		// Without the probe the fork is reaped first, so what it left in its group cannot be signalled safely: it is only
		// released from the stream after the wait delay.
		waitErr = cmd.Wait()
		guard.markReaped()
		close(stop)
		<-watcherDone
		readErr = awaitReader(btwWaitDelay, readDone, stdout)
	}
	// ErrWaitDelay means a process that left the group still holds stderr after a clean exit: the exit is clean.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}
	sink(forkTerminal(ctx, parser, readErr, waitErr, stderr.text()))
	return nil
}

// awaitReader waits for the reader of the fork's stdout to reach the end of the stream. When it has not by the deadline,
// the pipe is closed, which releases the reader: a process that outlived the fork holds it, and the answer was complete
// when the fork exited. The reader's error after that close is the intent, so it is not reported.
func awaitReader(delay time.Duration, done <-chan error, pipe *os.File) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case err := <-done:
		closeQuietly(pipe)
		return err
	case <-timer.C:
		closeQuietly(pipe)
		if err := <-done; err != nil {
			slog.Debug("leer la salida del fork de pi tras cerrarla", "error", err)
		}
		return nil
	}
}

// forkTerminal decides the one terminal event of a fork, from what it said and how it ended. A cancelled context wins,
// whatever the fork said. A failed answer keeps its message. A broken read or a non-zero exit fails the answer. Without
// text the fork fails as well; with text it is done.
func forkTerminal(ctx context.Context, parser *btwParser, readErr, waitErr error, stderr string) models.BtwEvent {
	switch {
	case ctx.Err() != nil:
		return models.NewBtwFailed(btwCancelled)
	case parser.failure != "":
		return models.NewBtwFailed(parser.failure)
	case errors.Is(readErr, bufio.ErrTooLong):
		return models.NewBtwFailed(withStderr(btwLineTooLong, stderr))
	case readErr != nil:
		return models.NewBtwFailed(withStderr("no se pudo leer la respuesta del fork", stderr))
	case waitErr != nil:
		return models.NewBtwFailed(exitFailure(waitErr, stderr))
	case parser.emitted:
		return models.NewBtwDone(parser.tokens)
	default:
		return models.NewBtwFailed(withStderr(btwNoAnswer, stderr))
	}
}

// exitFailure explains a fork that ended with an error: its exit code, or the signal that stopped it.
func exitFailure(waitErr error, stderr string) string {
	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) {
		return withStderr("el fork no terminó limpiamente", stderr)
	}
	if exitErr.ExitCode() < 0 {
		return withStderr("el fork terminó por una señal", stderr)
	}
	return withStderr(fmt.Sprintf("el fork terminó con error (código %d)", exitErr.ExitCode()), stderr)
}

// withStderr appends the last line the fork wrote to stderr, when there is one.
func withStderr(head string, stderr string) string {
	if stderr == "" {
		return head
	}
	return head + ": " + stderr
}

// btwStderr keeps the last non-blank line the fork wrote to stderr, to explain a failure. The copy goroutine of the
// process writes it while the runtime waits, so a mutex guards it.
type btwStderr struct {
	mu   sync.Mutex
	last string
}

// Write records the last non-blank line of p.
func (s *btwStderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range strings.Split(string(p), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			s.last = trimmed
		}
	}
	return len(p), nil
}

// text returns the kept line.
func (s *btwStderr) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// forkGuard sends the signals to the fork's group. A signal to a group is only safe while its leader pid is reserved, so
// nothing is sent once the fork is marked reaped.
type forkGuard struct {
	mu     sync.Mutex
	reaped bool
	kill   func() error
}

// signal kills the fork's group, unless the fork was marked reaped. It returns the error of the kill, if any.
func (g *forkGuard) signal() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reaped {
		return nil
	}
	return g.kill()
}

// markReaped records that the fork is reaped, or is about to be by the wait. No signal is sent after it.
func (g *forkGuard) markReaped() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reaped = true
}

// removeSessionDir removes the temporary session folder of a fork. Failing to remove it leaves a folder in the temp dir,
// which is logged, not failed: the answer does not depend on it.
func removeSessionDir(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		slog.Warn("no se pudo borrar la carpeta de sesión temporal del fork de pi", "error", err)
	}
}

// closeQuietly closes c. The error of a close is not actionable, except that it is logged for diagnosis.
func closeQuietly(c io.Closer) {
	if err := c.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.Debug("cerrar la salida del fork de pi", "error", err)
	}
}
