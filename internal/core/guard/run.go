package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// outputGrace is the last-resort wait for the output pipes after the command's tree was killed. Killing the tree closes
// the pipes of every process that held them, so the wait ends at once; the grace only bounds a pipe that stays open
// anyway (a holder that could not be seen or signalled), and then the pipes are closed by force.
const outputGrace time.Duration = 2 * time.Second

// capture is one output stream after it was read with its cap.
type capture struct {
	data      string
	truncated bool
	err       error
}

// readCapped keeps at most limit bytes of r. The rest is read and discarded, so the writer never blocks on a full
// pipe, but memory stays bounded by limit.
func readCapped(r io.Reader, limit int) capture {
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(r, int64(limit))); err != nil {
		return capture{data: buf.String(), err: ignoreClosed(err)}
	}
	extra, err := io.Copy(io.Discard, r)
	return capture{data: buf.String(), truncated: extra > 0, err: ignoreClosed(err)}
}

// ignoreClosed drops the error that reading a pipe returns after the executor closed it itself.
func ignoreClosed(err error) error {
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

// closeQuietly closes files the caller has finished with. A second close of the same file is harmless.
func closeQuietly(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// runProcess starts argv in root with the scrubbed environment and stdin on /dev/null, in its own process group. It
// returns when the process has exited, or when timeout or ctx ends it; in both cases the whole tree is killed, so no
// background child survives: the group, every descendant of the command, and every process that still holds its output
// pipes. A timeout is a result (TimedOut); a cancelled ctx is an error.
func runProcess(ctx context.Context, argv []string, root string, timeout time.Duration, maxOutput int) (Result, error) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return Result{}, fmt.Errorf("open %s: %w", os.DevNull, err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		closeQuietly(devNull)
		return Result{}, fmt.Errorf("create stdout pipe: %w", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeQuietly(devNull, outR, outW)
		return Result{}, fmt.Errorf("create stderr pipe: %w", err)
	}
	// The parent keeps its write ends only until the child has them; readers see end of file when the child and any
	// child it left behind have closed them.
	defer closeQuietly(devNull, outW, errW)

	// The command context never cancels: killing the tree on timeout or cancellation is done below, because exec would
	// kill only the leader.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Env = scrubbedEnv(root)
	cmd.Stdin = devNull
	cmd.Stdout = outW
	cmd.Stderr = errW
	if err := setProcessGroup(cmd); err != nil {
		closeQuietly(outR, errR)
		return Result{}, err
	}
	sealInheritedFDs()
	if err := cmd.Start(); err != nil {
		closeQuietly(outR, errR)
		return Result{}, fmt.Errorf("start %s: %w", argv[0], err)
	}
	closeQuietly(devNull, outW, errW)
	// Recording starts at once: a child that leaves the group is only findable while its parent lives.
	tree := watchTree(ctx, cmd.Process.Pid)

	var stdout, stderr capture
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		defer closeQuietly(outR)
		stdout = readCapped(outR, maxOutput)
	}()
	go func() {
		defer readers.Done()
		defer closeQuietly(errR)
		stderr = readCapped(errR, maxOutput)
	}()

	// cmd.Wait only reaps the leader: the pipes are plain files, so no copy goroutine holds Wait back. The goroutine
	// is owned here and its result is always received below.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var (
		waitErr   error
		timedOut  bool
		cancelled bool
		killErr   error
	)
	select {
	case waitErr = <-waitCh:
		// The leader exited. Whatever it left running, in the group or outside it, is killed now, while the pipes may
		// still be open: that is what would otherwise keep the run waiting.
		killErr = killTree(ctx, tree, outR, errR)
	case <-runCtx.Done():
		cancelled = ctx.Err() != nil
		timedOut = !cancelled
		// The tree is killed while the leader still lives: its children are found through it. Only then is the leader
		// killed on its own, for a process that moved out of the group (bwrap does).
		killErr = errors.Join(killTree(ctx, tree, outR, errR), killLeader(cmd))
		waitErr = <-waitCh
	}

	readersDone := make(chan struct{})
	go func() {
		readers.Wait()
		close(readersDone)
	}()
	grace := time.NewTimer(outputGrace)
	select {
	case <-readersDone:
	case <-grace.C:
		closeQuietly(outR, errR)
		<-readersDone
	}
	grace.Stop()

	var exitErr *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exitErr) {
		return Result{}, errors.Join(killErr, fmt.Errorf("wait for %s: %w", argv[0], waitErr))
	}
	res := Result{
		ExitCode:  cmd.ProcessState.ExitCode(),
		Stdout:    stdout.data,
		Stderr:    stderr.data,
		Truncated: stdout.truncated || stderr.truncated,
		TimedOut:  timedOut,
	}
	var cancelErr error
	if cancelled {
		cancelErr = fmt.Errorf("run %s: %w", argv[0], ctx.Err())
	}
	return res, errors.Join(cancelErr, killErr, stdout.err, stderr.err)
}

// killLeader kills the command process itself. It covers a process that moved to its own session (bwrap does) and so is
// outside the group. A process that already finished is not an error.
func killLeader(cmd *exec.Cmd) error {
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill command process: %w", err)
	}
	return nil
}
