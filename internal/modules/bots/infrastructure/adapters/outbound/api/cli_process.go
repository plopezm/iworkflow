package api

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	// maxCLIStderr caps what is kept of stderr. It is read only to tell a missing login apart and is never returned.
	maxCLIStderr = 64 << 10
	// cliKillGrace bounds how long the output pipes may stay open after the kill.
	cliKillGrace = 5 * time.Second
)

// cliCall is one run of a vendor CLI: its binary and arguments, its environment, the folder it runs in, the prompt it reads
// on stdin, and the limits of the run.
type cliCall struct {
	binary  string
	args    []string
	env     []string
	dir     string
	prompt  string
	timeout time.Duration
	maxOut  int
}

// cliOutcome is what one run left behind. startErr is set when the CLI did not start. runErr is how the CLI exited; timedOut
// says the timeout ended it, and ctxErr is set when the caller's context ended it. ioErr is a failure of the output pipes or
// of the kill; it means something only when the CLI exited on its own.
type cliOutcome struct {
	stdout   *cappedBuffer
	stderr   *cappedBuffer
	startErr error
	runErr   error
	ioErr    error
	timedOut bool
	ctxErr   error
}

// runCLI runs one call. It feeds the prompt on stdin, keeps the capped output, and kills the whole process tree at the
// timeout or when ctx is done. Errors never carry stderr or the prompt: the caller decides what to report.
func runCLI(ctx context.Context, call cliCall) cliOutcome {
	runCtx, cancel := context.WithTimeout(ctx, call.timeout)
	defer cancel()

	outcome := cliOutcome{stdout: newCappedBuffer(call.maxOut), stderr: newCappedBuffer(maxCLIStderr)}
	// The output goes to our own pipes, not to exec's copy goroutines: the write ends are handed to the CLI, and the read
	// ends let the kill find whatever still holds them open.
	outR, outW, err := os.Pipe()
	if err != nil {
		outcome.startErr = err
		return outcome
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeFiles(outR, outW)
		outcome.startErr = err
		return outcome
	}
	// The command context never cancels: the tree is killed below, while the CLI still lives, because exec would kill
	// only the CLI and its children would be lost.
	cmd := exec.CommandContext(context.WithoutCancel(runCtx), call.binary, call.args...)
	cmd.Dir = call.dir
	cmd.Env = call.env
	cmd.Stdin = strings.NewReader(call.prompt)
	cmd.Stdout = outW
	cmd.Stderr = errW
	cmd.WaitDelay = cliKillGrace
	startInGroup(cmd)
	if err := cmd.Start(); err != nil {
		closeFiles(outR, outW, errR, errW)
		outcome.startErr = err
		return outcome
	}
	// The parent keeps its write ends only until the CLI has them: readers see end of file once the CLI and anything it
	// left behind have closed them.
	closeFiles(outW, errW)
	// Recording starts at once: a process that leaves the group is only findable while its parent lives.
	tree := watchCall(ctx, cmd)

	var readers sync.WaitGroup
	var copyErrs [2]error
	readers.Add(2)
	go func() {
		defer readers.Done()
		defer closeFiles(outR)
		// The buffer never fails a write, so the copy only fails when the pipe itself does.
		_, copyErrs[0] = io.Copy(outcome.stdout, outR)
	}()
	go func() {
		defer readers.Done()
		defer closeFiles(errR)
		_, copyErrs[1] = io.Copy(outcome.stderr, errR)
	}()

	// cmd.Wait only reaps the CLI: the pipes are plain files, so no copy goroutine holds Wait back (stdin is a reader
	// whose write ends at the pipe buffer or at WaitDelay). The goroutine is owned here and its result is always received.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var runErr, killErr error
	select {
	case runErr = <-waitCh:
		// The CLI exited: whatever it left running is killed now, while the pipes may still be open.
		killErr = killCall(ctx, tree, outR, errR)
	case <-runCtx.Done():
		// The tree is killed while the CLI still lives, so its children are found through it.
		killErr = killCall(ctx, tree, outR, errR)
		runErr = <-waitCh
	}

	readersDone := make(chan struct{})
	go func() {
		readers.Wait()
		close(readersDone)
	}()
	grace := time.NewTimer(cliKillGrace)
	select {
	case <-readersDone:
	case <-grace.C:
		// Last resort: a pipe that stays open after the kill is closed by force, so the call still returns.
		closeFiles(outR, errR)
		<-readersDone
	}
	grace.Stop()

	outcome.runErr = runErr
	outcome.ioErr = errors.Join(killErr, copyErrs[0], copyErrs[1])
	outcome.timedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded)
	outcome.ctxErr = ctx.Err()
	return outcome
}
