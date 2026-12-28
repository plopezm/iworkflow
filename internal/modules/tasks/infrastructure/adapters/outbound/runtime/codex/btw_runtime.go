//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical across runtimes.
package codex

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/core/env"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// btwMaxLineBytes bounds one stdout line of a fork. A longer line ends the answer as unreadable.
	btwMaxLineBytes = 4 << 20
	// btwReadBufferBytes is the first size of the line buffer; the buffer grows up to btwMaxLineBytes.
	btwReadBufferBytes = 64 << 10
	// btwMessageRunes bounds the text of a failure taken from the fork.
	btwMessageRunes = 300
	// btwCancelled is the message of an answer cut short by its context.
	btwCancelled = "cancelled"
	// btwMaxSessionBytes bounds the session id a fork is asked for.
	btwMaxSessionBytes = 128
	// btwWaitDelay bounds how long the runtime waits for the fork's pipes once the fork has exited. A descendant of the fork that
	// left its process group and kept stdout or stderr open would otherwise hang the question.
	btwWaitDelay = 2 * time.Second
)

// btwDisabledFeatures switch off the features of the CLI that a side question does not need, by the names `codex features
// list` prints (CLI 0.180.0). The shell tools stay on: the read-only sandbox bounds them, and they let the fork read the
// worktree. Hooks are off, as claude's btw turns its hooks off. The MCP servers are not switched off by a feature: each one
// of the config files the fork loads is disabled server by server (btw_mcp.go).
var btwDisabledFeatures = []string{
	"apps", "plugins", "remote_plugin", "tool_suggest", "hooks", "browser_use", "in_app_browser", "computer_use",
	"image_generation", "view_image", "goals", "sleep_tool",
}

// BtwRuntimeAdapter answers the btw questions of a codex chat. It forks the chat thread in its own `codex app-server`, one
// process per question: the fork is ephemeral, so the chat thread is never written, and it runs read-only with its approvals
// declined. Its process is killed with the answer. mcp is nil when the arguments are fixed (tests): then nothing is read.
type BtwRuntimeAdapter struct {
	program string
	args    []string
	mcp     *btwMCPConfig
}

var _ outbound.BtwRuntime = (*BtwRuntimeAdapter)(nil)

// NewBtwRuntimeAdapter builds the real btw runtime: `<program> app-server` with the features above switched off, and every MCP
// server of the codex config disabled for the fork.
func NewBtwRuntimeAdapter(program string) *BtwRuntimeAdapter {
	return newBtwRuntimeAdapter(program, btwSystemCodexConfig)
}

// newBtwRuntimeAdapter builds the real btw runtime, reading the system config from systemConfig ("" for none).
func newBtwRuntimeAdapter(program string, systemConfig string) *BtwRuntimeAdapter {
	args := []string{appServerSubcommand}
	for _, feature := range btwDisabledFeatures {
		args = append(args, "--disable="+feature)
	}
	return &BtwRuntimeAdapter{program: program, args: args, mcp: &btwMCPConfig{systemConfig: systemConfig, loginHome: loginCodexHome}}
}

// NewBtwRuntimeAdapterWithCommand runs an arbitrary command that speaks the app-server protocol (useful in tests).
func NewBtwRuntimeAdapterWithCommand(program string, args []string) *BtwRuntimeAdapter {
	return &BtwRuntimeAdapter{program: program, args: slices.Clone(args)}
}

// forkArgs returns the arguments of the fork in cwd. The MCP overrides go before the subcommand, as global flags of codex. A
// config that cannot be read, or a server name that cannot be written, is an error: the fork must not start then.
func (a *BtwRuntimeAdapter) forkArgs(cwd string, host []env.Var) ([]string, error) {
	if a.mcp == nil {
		return slices.Clone(a.args), nil
	}
	forkEnv := env.SessionEnv(host)
	if a.mcp.loginHome != nil {
		// The fork's login shell may export a CODEX_HOME of its own: the servers are read from the home codex will read there.
		home, err := a.mcp.loginHome(host)
		if err != nil {
			return nil, err
		}
		if home != "" {
			forkEnv = append(forkEnv, env.Var{Key: "CODEX_HOME", Value: home})
		}
	}
	overrides, err := a.mcp.overrideArgs(cwd, forkEnv)
	if err != nil {
		return nil, err
	}
	return append(overrides, a.args...), nil
}

// Ask forks the chat thread sessionRef in cwd and asks it question, streaming the answer to sink. Once the fork has started,
// every outcome ends with exactly one terminal event, which is the last one, and Ask returns nil. Ask returns an error only
// when no fork was started, or when codex no longer has the thread: then it returns werrors.ErrBtwSessionGone with no event.
// Cancelling ctx stops the fork and ends the answer as cancelled.
func (a *BtwRuntimeAdapter) Ask(ctx context.Context, _ models.TaskID, cwd string, sessionRef string, question models.BtwQuestion, sink func(models.BtwEvent)) error {
	if cwd == "" || strings.TrimSpace(sessionRef) == "" || len(sessionRef) > btwMaxSessionBytes {
		return werrors.ErrBtwNotRunnable
	}
	host := hostEnvironment()
	args, err := a.forkArgs(cwd, host)
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se lanza el fork de /btw: no se pudo leer la configuración de codex para desactivar sus servidores MCP: %v", err))
	}
	invocation := env.LoginShellInvocation(a.program, args, host)
	cmd := exec.Command(invocation.Shell, invocation.Args...) //nolint:noctx // ctx is honoured by the watcher below, which kills the group
	cmd.Env = env.Strings(invocation.Env)
	cmd.Dir = cwd
	setForkGroup(cmd)
	cmd.WaitDelay = btwWaitDelay
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	// The answer is read from a pipe this runtime owns, not from StdoutPipe: Wait closes a StdoutPipe as soon as the process exits,
	// which would drop an answer still in it. Here the process is reaped by its own goroutine, and the read ends when the pipe does.
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		closeQuietly(stdin)
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	cmd.Stdout = stdoutWrite
	stderr := &btwStderr{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		closeQuietly(stdoutWrite)
		closeQuietly(stdoutRead)
		return werrors.Runtime(fmt.Sprintf("no se pudo lanzar %s: %v", a.program, err))
	}
	closeQuietly(stdoutWrite) // the fork holds its own copy of the write end

	protocol := newBtwProtocol(cwd, sessionRef, question.String())
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait() // reaps the fork; a pipe a descendant still holds is closed by Wait after WaitDelay
		close(exited)
	}()
	stop := make(chan struct{})
	watched := make(chan struct{})
	// closedAfterExit is set by the watcher before it closes; it is read only after watched is closed.
	closedAfterExit := false
	go func() {
		defer close(watched)
		select {
		case <-ctx.Done():
			killForkGroup(cmd)
			// A descendant that kept the pipe open must not keep the read of the answer blocked.
			closeQuietly(stdoutRead)
		case <-exited:
			// The fork is gone, but a descendant may still hold the pipe: the answer it wrote is read first, and the pipe is closed
			// after the grace period, so the question ends instead of waiting for a cancel that never comes.
			timer := time.NewTimer(btwWaitDelay)
			defer timer.Stop()
			select {
			case <-timer.C:
				closedAfterExit = true
				closeQuietly(stdoutRead)
			case <-stop:
			}
		case <-stop:
		}
	}()
	terminal, readErr := runForkProtocol(stdin, stdoutRead, protocol, sink)
	close(stop)
	<-watched
	closeQuietly(stdoutRead)
	// The fork is over: what it started goes with it. It is killed while alive, or as a group after its exit.
	killForkGroup(cmd)
	closeQuietly(stdin)
	<-exited
	if waitErr != nil {
		slog.Debug("el fork de /btw terminó con error", "error", waitErr)
	}

	switch {
	case ctx.Err() != nil:
		sink(models.NewBtwFailed(btwCancelled))
		return nil
	case protocol.Gone() && !protocol.Streamed():
		return werrors.ErrBtwSessionGone
	case terminal != nil:
		sink(*terminal)
		return nil
	case readErr != nil && !closedAfterExit:
		sink(models.NewBtwFailed(withStderrText("no se pudo leer la respuesta del fork", stderr.text())))
		return nil
	default:
		sink(models.NewBtwFailed(withStderrText("el fork terminó sin respuesta", stderr.text())))
		return nil
	}
}

// runForkProtocol writes the lines of the protocol to the fork and reads its answer until the fork ends. Events that are not
// terminal reach sink as they arrive; the terminal one is returned, so the caller sends it last. The returned error is the
// read or write that stopped the exchange, if any.
func runForkProtocol(stdin io.Writer, stdout io.Reader, protocol *btwProtocol, sink func(models.BtwEvent)) (*models.BtwEvent, error) {
	if err := writeLines(stdin, protocol.Start()); err != nil {
		return nil, err
	}
	var terminal *models.BtwEvent
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, btwReadBufferBytes), btwMaxLineBytes)
	for scanner.Scan() {
		for _, event := range protocol.Decode(scanner.Text()) {
			if event.Kind.Terminal() {
				held := event
				terminal = &held
				continue
			}
			sink(event)
		}
		if err := writeLines(stdin, protocol.TakeOutgoing()); err != nil {
			return terminal, err
		}
		if protocol.Done() {
			break
		}
	}
	return terminal, scanner.Err()
}

// writeLines writes each line, with its line ending, to the fork.
func writeLines(w io.Writer, lines []string) error {
	for _, line := range lines {
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return fmt.Errorf("write to the fork: %w", err)
		}
	}
	return nil
}

// btwStderr keeps the last non-blank line the fork wrote to stderr, to explain a failure. The copy goroutine of the process
// writes it while the runtime waits, so a mutex guards it.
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
			s.last = truncate(trimmed, btwMessageRunes)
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

// withStderrText appends the last line the fork wrote to stderr, when there is one.
func withStderrText(head string, stderr string) string {
	if stderr == "" {
		return head
	}
	return head + ": " + stderr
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

// closeQuietly closes c. The error of a close is not actionable, so it is only logged.
func closeQuietly(c io.Closer) {
	if err := c.Close(); err != nil {
		slog.Debug("cerrar la entrada del fork de /btw", "error", err)
	}
}
