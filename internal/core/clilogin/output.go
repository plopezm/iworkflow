package clilogin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// Output runs a short CLI command (a status probe) and returns what it printed on stdout, kept to maxOutput bytes. Stderr is
// discarded: a warning there must never make the answer unreadable. The command gets no stdin and its own process group, and it is killed with its group at the timeout or when ctx ends. A
// non-zero exit is returned as an error next to the output: a status command may print its answer and exit non-zero.
// Errors never carry the output.
func Output(ctx context.Context, binary string, args []string, env []string, timeout time.Duration) ([]byte, error) {
	return capture(ctx, binary, args, env, timeout, false)
}

// OutputStderr is Output for a CLI that answers on stderr, as `codex login status` does. It returns what the command printed on
// stderr, kept to maxOutput bytes; stdout is discarded. The rules are the same: no stdin, its own process group, killed at the
// timeout, and an error never carries the output.
func OutputStderr(ctx context.Context, binary string, args []string, env []string, timeout time.Duration) ([]byte, error) {
	return capture(ctx, binary, args, env, timeout, true)
}

// capture runs the command and returns the stream the caller asked for.
func capture(ctx context.Context, binary string, args []string, env []string, timeout time.Duration, stderr bool) ([]byte, error) {
	if binary == "" {
		return nil, errors.New("clilogin: a command needs a binary")
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out bytes.Buffer
	capped := &cappedWriter{buf: &out, limit: maxOutput}
	// The command context never cancels the process: the group is killed below, so what the CLI started dies too.
	cmd := exec.CommandContext(context.WithoutCancel(runCtx), binary, args...)
	cmd.Env = env
	if stderr {
		cmd.Stderr = capped
	} else {
		cmd.Stdout = capped
		// Stderr is nil: the null device takes it, so it never reaches the answer.
	}
	cmd.WaitDelay = killGrace
	setGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("clilogin: start the command: %w", err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var err error
	select {
	case err = <-waitCh:
	case <-runCtx.Done():
		killGroup(cmd)
		killed := <-waitCh // the CLI was killed above: its exit status is expected and not reported
		_ = killed
		return out.Bytes(), fmt.Errorf("clilogin: the command did not finish: %w", runCtx.Err())
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return out.Bytes(), fmt.Errorf("clilogin: the command exited with status %d", exitErr.ExitCode())
		}
		return out.Bytes(), fmt.Errorf("clilogin: the command failed: %w", err)
	}
	return out.Bytes(), nil
}

// cappedWriter keeps at most limit bytes and never fails a write.
type cappedWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	if room := w.limit - w.buf.Len(); room > 0 {
		if len(p) > room {
			w.buf.Write(p[:room])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}
