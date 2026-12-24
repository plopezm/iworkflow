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
	// btwWaitDelay bounds how long the pipes of a fork may stay open after it exited, so a grandchild that keeps stdout or
	// stderr open cannot hold the answer. The pipes share this one bound.
	btwWaitDelay = 2 * time.Second
	// btwCancelled is the message of an answer cut short by its context.
	btwCancelled = "cancelled"
	// btwSessionGoneText is what claude writes on stderr when the session it is asked to resume does not exist.
	btwSessionGoneText = "No conversation found with session ID"
)

// forkSessionArg is the flag that picks the session a fork continues: the task's own session by its id, or the latest
// session of the folder when no valid id is stored. A value that is not a session id never reaches the command line.
func forkSessionArg(sessionID string) string {
	if validSessionID(sessionID) {
		return "--resume=" + sessionID
	}
	return "--continue"
}

// validSessionID reports whether id has the shape of a claude session id: a UUID, which is letters, digits and dashes,
// and never starts with a dash, so it cannot be read as a flag.
func validSessionID(id string) bool {
	if id == "" || len(id) > 128 || id[0] == '-' {
		return false
	}
	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

// btwReadOnlyTools are the only tools a fork may use: it reads and searches the worktree, and never writes it.
const btwReadOnlyTools = "Read,Grep,Glob"

// btwSettings is merged over the user settings of the fork: no hook of theirs may run during a side question.
const btwSettings = `{"disableAllHooks":true}`

// forkWait is how a fork is waited for on a platform: its exit probe, and the bound on the pipes a fork leaves open.
type forkWait struct {
	// probe reports whether the fork exited without being reaped; see probeForkExit.
	probe func(pid int) bool
	// ownStderr reads stderr through a pipe of the adapter, not through exec's copy. exec waits for its copy with its own
	// wait delay, so a fork reaped first with its stderr copied would get two bounds; with its own pipe it gets one.
	ownStderr bool
	// delay bounds how long the pipes of the fork may stay open after it exited; see btwWaitDelay.
	delay time.Duration
}

// btwArgs returns the arguments of one read-only fork. It forks the session the task's main agent reported (sessionID,
// resumed by its id), or the latest session of the folder when there is none, with --fork-session, so the main
// conversation is never written, and nothing is persisted (--no-session-persistence). The question is not an argument:
// ask sends it on stdin, so it never shows in the process list and no text of it can be read as a flag. It returns a
// fresh slice on every call.
func btwArgs(sessionID string) []string {
	return []string{
		"-p",
		forkSessionArg(sessionID),
		"--fork-session",
		"--no-session-persistence",
		"--tools", btwReadOnlyTools,
		"--strict-mcp-config",
		// The fork inherits the user's settings; their hooks (memory capture, telemetry, gates) would record the
		// side question outside the task, so every hook and slash command is switched off.
		"--settings", btwSettings,
		"--disable-slash-commands",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
	}
}

// Ask forks the session of the task (sessionRef, or the latest session of the folder when it is empty) in cwd, sends it
// question and streams the answer to sink. Once the fork has
// started, every outcome (answer, failure or cancellation) ends with exactly one terminal event, which is the last
// one, and Ask returns nil. Ask returns an error only when no fork was started: the folder is empty, or the launch
// failed. The one exception is a resumed session that claude no longer has, when the fork streamed nothing: Ask then
// returns werrors.ErrBtwSessionGone and sends no terminal event, so the caller can forget the session and ask again. The fork is not in the process registry of the task, so the main agent is not touched.
func (a *StreamRuntimeAdapter) Ask(ctx context.Context, _ models.TaskID, cwd string, sessionRef string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	return a.ask(ctx, cwd, sessionRef, question, sink, platformForkWait())
}

// ask is Ask with the wait given, so the path of a platform without the exit probe can be tested on any platform.
func (a *StreamRuntimeAdapter) ask(ctx context.Context, cwd string, sessionRef string, question models.BtwQuestion, sink func(models.BtwEvent), wait forkWait) error {
	if cwd == "" {
		return werrors.ErrBtwNotRunnable
	}
	invocation := env.LoginShellInvocation(a.program, btwArgs(sessionRef), a.hostEnv())
	// The lifetime of the fork is bound to ctx by runFork, which kills its group when ctx is cancelled.
	cmd := exec.Command(invocation.Shell, invocation.Args...) //nolint:noctx // ctx is honoured by runFork, which kills the group
	cmd.Env = env.Strings(invocation.Env)
	cmd.Dir = cwd
	// The question is the whole of stdin: exec closes it after the copy, so the fork reads it to its end and starts.
	cmd.Stdin = strings.NewReader(question.String())
	startForkGroup(cmd)
	// The stream is an os.Pipe owned here, not an exec pipe: the reader must outlive the wait for the fork, so a
	// descendant holding its end can be released after the wait delay instead of blocking the answer.
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	cmd.Stdout = stdoutWriter
	stderr := &btwStderr{}
	cmd.Stderr = stderr
	var stderrPipe, stderrWriter *os.File
	if wait.ownStderr {
		stderrPipe, stderrWriter, err = os.Pipe()
		if err != nil {
			closeQuietly(stdout)
			closeQuietly(stdoutWriter)
			return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
		}
		cmd.Stderr = stderrWriter
	}
	cmd.WaitDelay = wait.delay
	if err := cmd.Start(); err != nil {
		closeQuietly(stdout)
		closeQuietly(stdoutWriter)
		if stderrPipe != nil {
			closeQuietly(stderrPipe)
			closeQuietly(stderrWriter)
		}
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	// Only the fork and what it started hold the write ends now, so the end of each stream is the end of their output.
	closeQuietly(stdoutWriter)
	if stderrWriter != nil {
		closeQuietly(stderrWriter)
	}
	return runFork(ctx, cmd, stdout, stderrPipe, stderr, sink, wait, validSessionID(sessionRef))
}

// runFork streams the answer of a started fork to sink and emits its terminal event last. The reader runs in its own
// goroutine and is joined before runFork returns, so no goroutine outlives the call. A watcher kills the fork's group
// when ctx is cancelled and is stopped before the fork is reaped. The terminal event is decided after the wait, when
// the exit status and stderr are complete.
//
// When the probe reports that the fork exited without being reaped, its pid and group id are still reserved, so the
// leftover processes it left in the group are killed before the reap, and a pipe still held by them is released after
// the wait delay. Without the probe the fork is reaped first, and its pipes share one wait delay measured from the reap.
// stderrPipe is the stderr of the fork when it has a pipe of its own, and nil when exec copies it. resumed tells whether the
// fork resumed a stored session: only then can a missing session be reported as ErrBtwSessionGone, which is returned
// instead of a terminal event when the fork streamed nothing.
func runFork(ctx context.Context, cmd *exec.Cmd, stdout *os.File, stderrPipe *os.File, stderr *btwStderr, sink func(models.BtwEvent), wait forkWait, resumed bool) error {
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
	// streamed is set by the reader before its first event reaches the sink. It is read only after the reader is joined.
	streamed := false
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
				streamed = true
				sink(event)
			}
		})
	}()

	// drains lists the pipes the answer waits for, stdout first. stderr is only in it when the fork has a pipe of its own.
	drains := []pipeDrain{{done: readDone, pipe: stdout}}
	if stderrPipe != nil {
		stderrDone := make(chan error, 1)
		go func() {
			_, err := io.Copy(stderr, stderrPipe)
			stderrDone <- err
		}()
		drains = append(drains, pipeDrain{done: stderrDone, pipe: stderrPipe})
	}

	var readErr, waitErr error
	if wait.probe(cmd.Process.Pid) {
		// The fork exited and is not reaped yet: its group can still be signalled, so the watcher is stopped and what it
		// left in the group is killed, which releases a pipe they held. Then the fork is reaped.
		stopWatcher()
		if err := leader.signal(); err != nil {
			slog.Warn("no se pudo matar los procesos que dejó el fork de /btw", "error", err)
		}
		readErr = awaitPipes(wait.delay, drains...)
		leader.markReaped()
		waitErr = cmd.Wait()
	} else {
		// Without the probe the fork must be reaped to be waited for, so the watcher stays alive during the wait and stops
		// after the reap. A cancel during the wait still kills the group. With its own pipes the fork is copied by no exec
		// goroutine, so the wait returns at the reap and the pipes are bounded from there.
		waitErr = cmd.Wait()
		leader.markReaped()
		stopWatcher()
		readErr = awaitPipes(wait.delay, drains...)
	}
	// ErrWaitDelay means a process that left the group still holds stderr after the fork exited cleanly, so the exit
	// status is clean and the answer is not failed for it.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}
	// A resumed session that claude no longer has fails before any answer. A cancelled fork is not reported as gone.
	if resumed && !streamed && ctx.Err() == nil && stderr.sessionGone() {
		return werrors.ErrBtwSessionGone
	}
	sink(forkTerminal(ctx, terminal, readErr, waitErr, stderr.text()))
	return nil
}

// pipeDrain is the reader of one pipe of the fork: done reports the end of its read, and pipe is closed to release it.
type pipeDrain struct {
	done <-chan error
	pipe *os.File
}

// awaitPipes waits for the readers of the fork's pipes to reach the end of their streams. They share one deadline of
// delay from the call, so the wait is bounded by delay however many pipes a process left open: a pipe still open when the
// deadline passes is closed, which releases its reader. The close is not an error, since the fork said what it had to
// say and only a process it left behind holds the pipe. Every pipe is closed once its reader is done, so no descriptor of
// the fork outlives the answer. It returns the error of the first drain, the stdout.
func awaitPipes(delay time.Duration, drains ...pipeDrain) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	var firstErr error
	expired := false
	for i, drain := range drains {
		if !expired {
			select {
			case err := <-drain.done:
				closeQuietly(drain.pipe)
				if i == 0 {
					firstErr = err
				} else if err != nil {
					// stderr does not decide the answer, but a broken read of it must not vanish.
					slog.Warn("leer la salida de error del fork de /btw", "error", err)
				}
				continue
			case <-timer.C:
				expired = true
			}
		}
		closeQuietly(drain.pipe)
		// The reader's error is the read this close interrupted, so it is only logged: the close was the intent.
		if err := <-drain.done; err != nil {
			slog.Debug("leer una salida del fork de /btw tras cerrarla", "error", err)
		}
	}
	return firstErr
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
	// gone is set when the fork wrote that the session it resumed does not exist.
	gone bool
}

// Write records the last non-blank line of p, and whether a line says the resumed session is gone.
func (s *btwStderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range strings.Split(string(p), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			s.last = truncateChars(trimmed, btwMessageRunes)
			if strings.Contains(trimmed, btwSessionGoneText) {
				s.gone = true
			}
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

// sessionGone reports whether the fork wrote that the session it resumed does not exist.
func (s *btwStderr) sessionGone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone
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
