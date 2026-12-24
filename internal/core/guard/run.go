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

// closeQuietly closes files the caller has finished with. A second close of the same file is harmless, and a nil file
// is ignored.
func closeQuietly(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// openStdin returns the file the command reads on its standard input and, when there is input, the write end that
// feeds it. Without input the command reads /dev/null, as it always has. With input the read end is a pipe: the input
// is written into the write end, which is then closed, so the command reads the input and then end of file.
func openStdin(input []byte) (read *os.File, write *os.File, err error) {
	if len(input) == 0 {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			return nil, nil, fmt.Errorf("open %s: %w", os.DevNull, err)
		}
		return devNull, nil, nil
	}
	read, write, err = os.Pipe()
	if err != nil {
		return nil, nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	return read, write, nil
}

// feedStdin writes input into the write end and closes it. A command that stops reading early, or never reads, ends the
// write with an error; that is the command's own choice and not a failed run, so the error is not reported.
func feedStdin(write *os.File, input []byte) {
	_, _ = write.Write(input)
	_ = write.Close()
}

// runProcess starts argv in root with the scrubbed environment, its standard input set to stdin (or /dev/null when stdin
// is empty), in its own process group. It returns when the process has exited, or when timeout or ctx ends it; in both
// cases the whole tree is killed, so no background child survives: the group, every descendant of the command, and every
// process that still holds its output pipes. A timeout is a result (TimedOut); a cancelled ctx is an error.
//
// The input never reaches argv or the environment. It is written by a goroutine that this function owns and awaits, so a
// command that never reads its input cannot hold the run open.
func runProcess(ctx context.Context, argv []string, root string, timeout time.Duration, maxOutput int, stdin []byte) (Result, error) {
	stdinR, stdinW, err := openStdin(stdin)
	if err != nil {
		return Result{}, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		closeQuietly(stdinR, stdinW)
		return Result{}, fmt.Errorf("create stdout pipe: %w", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeQuietly(stdinR, stdinW, outR, outW)
		return Result{}, fmt.Errorf("create stderr pipe: %w", err)
	}
	// The parent keeps its write ends only until the child has them; readers see end of file when the child and any
	// child it left behind have closed them. The same holds for the input: the parent's copy of its read end is closed
	// once the child has it, so the feeder gets an error when the child is gone.
	defer closeQuietly(stdinR, stdinW, outW, errW)

	// The command context never cancels: killing the tree on timeout or cancellation is done below, because exec would
	// kill only the leader.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir = root
	cmd.Env = scrubbedEnv(root)
	// An *os.File is passed to the child as it is, so exec starts no copy goroutine for the input.
	cmd.Stdin = stdinR
	cmd.Stdout = outW
	cmd.Stderr = errW
	if err := setProcessGroup(cmd); err != nil {
		closeQuietly(outR, errR)
		return Result{}, err
	}
	if err := sealInheritedFDs(); err != nil {
		closeQuietly(outR, errR)
		return Result{}, fmt.Errorf("seal inherited descriptors, so the command does not start: %w", err)
	}
	if err := cmd.Start(); err != nil {
		closeQuietly(outR, errR)
		return Result{}, fmt.Errorf("start %s: %w", argv[0], err)
	}
	closeQuietly(stdinR, outW, errW)
	// Recording starts at once: a child that leaves the group is only findable while its parent lives.
	tree := watchTree(ctx, cmd.Process.Pid)

	// fed is closed when the feeder has ended. It is nil when there is no input, and then nothing waits for it.
	var fed chan struct{}
	if stdinW != nil {
		fed = make(chan struct{})
		go func() {
			defer close(fed)
			feedStdin(stdinW, stdin)
		}()
	}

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

	if fed != nil {
		// No process of the run is left, so nothing reads the input any more. Closing the write end releases a feeder that
		// is still blocked on a full pipe; the feeder is awaited here, so it ends with the run.
		closeQuietly(stdinW)
		<-fed
	}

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
