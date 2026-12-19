//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package claude

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

const (
	// btwMaxLineBytes bounds one stdout line of a fork. A longer line is discarded, not buffered.
	btwMaxLineBytes = 4 << 20
	// btwWaitDelay bounds how long the stdout of a fork may stay open after it exited, so a grandchild that keeps it
	// cannot hold the answer. It also bounds the wait for stderr.
	btwWaitDelay = 2 * time.Second
	// btwCancelled is the message of an answer cut short by its context.
	btwCancelled = "cancelled"
)

// btwReadOnlyTools are the only tools a fork may use: it reads and searches the worktree, and never writes it.
const btwReadOnlyTools = "Read,Grep,Glob"

// btwArgs returns the arguments of one read-only fork. It continues the session of the folder with --fork-session,
// so the main conversation is never written, and nothing is persisted (--no-session-persistence). The prompt comes
// after "--", so no prompt can be read as a flag. It returns a fresh slice on every call.
func btwArgs(prompt string) []string {
	return []string{
		"-p",
		"--continue",
		"--fork-session",
		"--no-session-persistence",
		"--tools", btwReadOnlyTools,
		"--strict-mcp-config",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--",
		prompt,
	}
}

// Ask forks the session of the folder cwd, sends it question and streams the answer to sink. Once the fork has
// started, every outcome (answer, failure or cancellation) ends with exactly one terminal event, which is the last
// one, and Ask returns nil. Ask returns an error only when no fork was started: the folder is empty, or the launch
// failed. The fork is not in the process registry of the task, so the main agent is not touched.
func (a *StreamRuntimeAdapter) Ask(ctx context.Context, _ models.TaskID, cwd string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	return a.ask(ctx, cwd, question, sink, probeForkExit)
}

// ask is Ask with the exit probe given, so the path of a platform without the probe can be tested on any platform.
func (a *StreamRuntimeAdapter) ask(ctx context.Context, cwd string, question models.BtwQuestion, sink func(models.BtwEvent), probe func(pid int) bool) error {
	if cwd == "" {
		return werrors.ErrBtwNotRunnable
	}
	invocation := env.LoginShellInvocation(a.program, btwArgs(question.String()), a.hostEnv())
	// The lifetime of the fork is bound to ctx by runFork, which kills its group when ctx is cancelled.
	cmd := exec.Command(invocation.Shell, invocation.Args...) //nolint:noctx // ctx is honoured by runFork, which kills the group
	cmd.Env = env.Strings(invocation.Env)
	cmd.Dir = cwd
	startForkGroup(cmd)
	// The stream is an os.Pipe owned here, not an exec pipe: the reader must outlive the wait for the fork, so a
	// descendant holding its end can be released after btwWaitDelay instead of blocking the answer.
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	cmd.Stdout = stdoutWriter
	stderr := &btwStderr{}
	cmd.Stderr = stderr
	cmd.WaitDelay = btwWaitDelay
	if err := cmd.Start(); err != nil {
		closeQuietly(stdout)
		closeQuietly(stdoutWriter)
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	// Only the fork and what it started hold the write end now, so the end of the stream is the end of their output.
	closeQuietly(stdoutWriter)
	runFork(ctx, cmd, stdout, stderr, sink, probe)
	return nil
}

// runFork streams the answer of a started fork to sink and emits its terminal event last. The reader runs in its own
// goroutine and is joined before runFork returns, so no goroutine outlives the call. A watcher kills the fork's group
// when ctx is cancelled and is stopped before the fork is reaped. The terminal event is decided after the wait, when
// the exit status and stderr are complete.
//
// When probe reports that the fork exited without being reaped, its pid and group id are still reserved, so the
// leftover processes it left in the group are killed before the reap, and a pipe still held by them is released after
// btwWaitDelay. Without the probe the fork is reaped first, and the same pipe bound applies.
func runFork(ctx context.Context, cmd *exec.Cmd, stdout *os.File, stderr *btwStderr, sink func(models.BtwEvent), probe func(pid int) bool) {
	leader := newForkLeader(func() error { return killForkGroup(cmd) })
	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			killFork(leader, stdout)
		case <-stop:
		}
	}()
	stopWatcher := func() {
		close(stop)
		<-watcherDone
	}

	// Only this goroutine calls sink for the events that are not terminal, so their order is the order of the fork.
	var terminal *models.BtwEvent
	readDone := make(chan error, 1)
	go func() {
		parser := newBtwStreamParser()
		readDone <- forEachLine(stdout, btwMaxLineBytes, func(line string) {
			for _, event := range parser.feed(line) {
				if event.Kind.Terminal() {
					// Held until the fork has exited: a clean exit is needed for the answer to count as done.
					held := event
					terminal = &held
					continue
				}
				sink(event)
			}
		})
	}()

	var readErr, waitErr error
	if probe(cmd.Process.Pid) {
		// The fork exited and is not reaped yet: its group can still be signalled, so the watcher is stopped and what it
		// left in the group is killed, which releases a pipe they held. Then the fork is reaped.
		stopWatcher()
		if err := leader.signal(); err != nil {
			slog.Warn("no se pudo matar los procesos que dejó el fork de /btw", "error", err)
		}
		readErr = awaitReader(readDone, stdout)
		leader.markReaped()
		waitErr = cmd.Wait()
	} else {
		// Without the probe the fork must be reaped to be waited for, so the watcher stays alive during the wait and stops
		// after the reap. A cancel during the wait still kills the group.
		waitErr = cmd.Wait()
		leader.markReaped()
		stopWatcher()
		readErr = awaitReader(readDone, stdout)
	}
	// ErrWaitDelay means a process that left the group still holds stderr after the fork exited cleanly, so the exit
	// status is clean and the answer is not failed for it.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}
	sink(forkTerminal(ctx, terminal, readErr, waitErr, stderr.text()))
}

// awaitReader returns the error of the reader once it reached the end of the stream. A pipe still open btwWaitDelay
// after the fork exited is closed here, which releases the reader: the close is not an error, since the fork said what
// it had to say and only a process it left behind holds the pipe.
func awaitReader(readDone <-chan error, stdout *os.File) error {
	timer := time.NewTimer(btwWaitDelay)
	defer timer.Stop()
	select {
	case err := <-readDone:
		return err
	case <-timer.C:
	}
	closeQuietly(stdout)
	// The reader's error is the read this close interrupted, so it is only logged: the close was the intent.
	if err := <-readDone; err != nil {
		slog.Debug("leer la salida del fork de /btw tras cerrarla", "error", err)
	}
	return nil
}

// killFork kills the fork and everything it started. It also closes stdout, so a reader still blocked on a process that
// left the group is released.
func killFork(leader *forkLeader, stdout io.Closer) {
	if err := leader.signal(); err != nil {
		slog.Warn("no se pudo matar el fork de /btw", "error", err)
	}
	closeQuietly(stdout)
}

// closeQuietly closes c. The error of a close is not actionable, except that it is logged for diagnosis.
func closeQuietly(c io.Closer) {
	if err := c.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.Debug("cerrar la salida del fork de /btw", "error", err)
	}
}

// forkLeader guards the signals sent to the fork's group. A signal to a group is only safe while its leader pid is
// reserved, that is before the fork is reaped: once the pid is reaped, another process may reuse it and its group id.
// So nothing is signalled after markReaped.
type forkLeader struct {
	mu     sync.Mutex
	reaped bool
	kill   func() error
}

// newForkLeader returns a guard that sends its signals with kill.
func newForkLeader(kill func() error) *forkLeader {
	return &forkLeader{kill: kill}
}

// signal kills the fork's group, unless the fork was marked reaped. The lock keeps markReaped from racing the kill.
func (l *forkLeader) signal() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reaped {
		return nil
	}
	return l.kill()
}

// markReaped records that the fork is reaped, or is about to be by the next Wait. No signal is sent after it.
func (l *forkLeader) markReaped() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reaped = true
}

// forkTerminal decides the one terminal event of a fork, from what it said and how it ended. A cancelled context wins,
// whatever the fork had said. A failed answer keeps its own message. A broken read or a non-zero exit fails an answer
// that said done, since the fork did not end cleanly. With no answer at all, the fork fails as well.
func forkTerminal(ctx context.Context, held *models.BtwEvent, readErr, waitErr error, stderr string) models.BtwEvent {
	switch {
	case ctx.Err() != nil:
		return models.NewBtwFailed(btwCancelled)
	case held != nil && held.Kind == models.BtwFailed:
		return *held
	case readErr != nil:
		return models.NewBtwFailed(withStderr("no se pudo leer la respuesta del fork", stderr))
	case waitErr != nil:
		return models.NewBtwFailed(exitFailure(waitErr, stderr))
	case held != nil:
		return *held
	default:
		return models.NewBtwFailed(withStderr("el fork terminó sin respuesta", stderr))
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
func withStderr(head, stderr string) string {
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
			s.last = truncateChars(trimmed, btwMessageRunes)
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

// hostEnvironment returns the environment of this process, which a fork inherits before the login shell filters it.
func hostEnvironment() []env.Var {
	entries := os.Environ()
	vars := make([]env.Var, 0, len(entries))
	for _, entry := range entries {
		key, value, found := strings.Cut(entry, "=")
		if found && key != "" {
			vars = append(vars, env.Var{Key: key, Value: value})
		}
	}
	return vars
}
