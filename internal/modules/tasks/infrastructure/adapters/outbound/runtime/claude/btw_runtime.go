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
	// btwWaitDelay bounds how long the pipes of a fork may stay open after it exited, so a grandchild that keeps them
	// cannot hold the answer.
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
	if cwd == "" {
		return werrors.ErrBtwNotRunnable
	}
	invocation := env.LoginShellInvocation(a.program, btwArgs(question.String()), a.hostEnv())
	// The lifetime of the fork is bound to ctx by runFork, which kills its group when ctx is cancelled.
	cmd := exec.Command(invocation.Shell, invocation.Args...) //nolint:noctx // ctx is honoured by runFork, which kills the group
	cmd.Env = env.Strings(invocation.Env)
	cmd.Dir = cwd
	startForkGroup(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	stderr := &btwStderr{}
	cmd.Stderr = stderr
	cmd.WaitDelay = btwWaitDelay
	if err := cmd.Start(); err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	runFork(ctx, cmd, stdout, stderr, sink)
	return nil
}

// runFork streams the answer of a started fork to sink and emits its terminal event last. The reader runs in this
// goroutine. A watcher kills the fork's group when ctx is cancelled. It stays alive until the fork has been waited for,
// so a cancel also reaches a fork that closed its stdout and kept running, and it is joined before runFork returns, so
// no goroutine outlives the call. The terminal event is decided after the wait, when the exit status and stderr are
// complete.
func runFork(ctx context.Context, cmd *exec.Cmd, stdout io.ReadCloser, stderr *btwStderr, sink func(models.BtwEvent)) {
	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
			killFork(cmd, stdout)
		case <-stop:
		}
	}()

	parser := newBtwStreamParser()
	var terminal *models.BtwEvent
	readErr := forEachLine(stdout, btwMaxLineBytes, func(line string) {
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
	waitErr := cmd.Wait()
	close(stop)
	<-watcherDone
	sink(forkTerminal(ctx, terminal, readErr, waitErr, stderr.text()))
}

// killFork kills the fork and everything it started. It also closes stdout, so a reader still blocked on a process that
// left the group is released; the error of that close is not actionable.
func killFork(cmd *exec.Cmd, stdout io.Closer) {
	if err := killForkGroup(cmd); err != nil {
		slog.Warn("no se pudo matar el fork de /btw", "error", err)
	}
	if err := stdout.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.Debug("cerrar la salida del fork de /btw", "error", err)
	}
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
