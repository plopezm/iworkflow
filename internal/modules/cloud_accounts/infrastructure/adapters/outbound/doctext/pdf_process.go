package doctext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// childKind is the kind of document a child process reads.
type childKind string

const (
	kindPDF  childKind = "pdf"
	kindDocx childKind = "docx"
)

const (
	// childEnv marks a child and names its kind: a child reads a document on stdin, writes its text to stdout and exits in
	// init.
	childEnv = "IWF_DOCTEXT_CHILD"
	// childDeadlineEnv carries the child's own deadline: the parent's timeout plus childDeadlineMargin.
	childDeadlineEnv = "IWF_DOCTEXT_CHILD_DEADLINE"
	// childDeadlineMargin is how far the child's own deadline lies beyond the parent's timeout, so the parent's kill is the
	// one that normally ends a child.
	childDeadlineMargin = 2 * time.Second
	// childTimeout is the time one document may take in a child, PDF or .docx alike.
	childTimeout = 20 * time.Second
	childMemory  = 512 << 20 // Linux data limit and watchdog ceiling
)

// Exit codes of a child. A child reports its verdict with one of them. exitRuntimeCrash is the code the Go runtime exits with
// when a parse crashes the child, and a signal ends a child with no code at all: both are document outcomes. Any other code is
// a host failure.
const (
	exitMisuse       = 1 // the child was started without a valid kind or deadline: the host is at fault
	exitRuntimeCrash = 2 // an unrecovered panic or a fatal error of the runtime while parsing
	exitTooLarge     = 3
	exitNotText      = 4
	exitMemory       = 5
	exitDeadline     = 6
)

// childSlots holds one token per child that runs at once, whatever its kind.
var childSlots = make(chan struct{}, 2)

func init() {
	if os.Getenv(childEnv) != "" {
		os.Exit(runChildProcess())
	}
}

// extractIsolated reads the text of a document in a child process of this binary, so a crash, runaway allocation or hang ends
// the child, not the server. A child that cannot run here is ErrReaderUnavailable; a document that crashes or exceeds a limit is
// ErrNotText or ErrTooLarge.
func extractIsolated(ctx context.Context, kind childKind, data []byte, timeout time.Duration) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", cerrors.ErrReaderUnavailable
	}
	return runChild(ctx, exe, kind, data, timeout)
}

// runChild runs exe as a child of the given kind with the document on its stdin and returns the text it writes to stdout. The
// child gets only its marker and its deadline; its stderr is discarded.
func runChild(ctx context.Context, exe string, kind childKind, data []byte, timeout time.Duration) (string, error) {
	select {
	case childSlots <- struct{}{}:
		defer func() { <-childSlots }()
	case <-ctx.Done():
		return "", fmt.Errorf("request stopped: %w", ctx.Err())
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := &capWriter{limit: models.MaxTextBytes, cancel: cancel}
	cmd := exec.CommandContext(runCtx, exe)
	cmd.Env = childEnvFor(kind, timeout)
	cmd.Stdin, cmd.Stdout, cmd.WaitDelay = bytes.NewReader(data), out, time.Second
	runErr := cmd.Run() // Run waits for the child, so a killed child is always reaped
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("request stopped: %w", ctx.Err())
	case out.over, errors.As(runErr, &exitErr) && exitErr.ExitCode() == exitTooLarge:
		return "", fmt.Errorf("%w: the text exceeds %d bytes", cerrors.ErrTooLarge, models.MaxTextBytes)
	case runCtx.Err() != nil:
		return "", notText("the document took too long to read")
	case runErr == nil:
		if out.buf.Len() == 0 {
			return "", notText("the document has no text")
		}
		return out.buf.String(), nil
	case errors.As(runErr, &exitErr) && isDocumentOutcome(exitErr.ExitCode()):
		return "", notText("the document could not be read")
	default:
		// The child could not start, or it exited with a code the protocol does not use: nothing is known about the file.
		return "", cerrors.ErrReaderUnavailable
	}
}

// isDocumentOutcome says whether a child's exit code, -1 for a signal, is a verdict on the document.
func isDocumentOutcome(code int) bool {
	switch code {
	case -1, exitRuntimeCrash, exitNotText, exitMemory, exitDeadline:
		return true
	default:
		return false
	}
}

// childEnvFor is the environment of a child: its kind and its own deadline, a margin above the parent's timeout.
func childEnvFor(kind childKind, timeout time.Duration) []string {
	return []string{
		childEnv + "=" + string(kind),
		childDeadlineEnv + "=" + (timeout + childDeadlineMargin).String(),
	}
}

// capWriter keeps the child's text up to limit; past it the write fails and cancel kills the child.
type capWriter struct {
	buf    bytes.Buffer
	limit  int
	cancel context.CancelFunc
	over   bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		w.over = true
		w.cancel()
		return 0, io.ErrShortWrite
	}
	return w.buf.Write(p) //nolint:wrapcheck // bytes.Buffer only grows in memory
}

// runChildProcess reads a document from stdin, writes its text to stdout and returns the exit code.
func runChildProcess() int {
	kind := childKind(os.Getenv(childEnv))
	if kind != kindPDF && kind != kindDocx {
		return exitMisuse
	}
	deadline, err := time.ParseDuration(os.Getenv(childDeadlineEnv))
	if err != nil || deadline <= 0 {
		return exitMisuse
	}
	// The parent kills the child at its timeout; this ends the child if that kill cannot reach it.
	time.AfterFunc(deadline, func() { os.Exit(exitDeadline) })
	debug.SetMaxStack(64 << 20) // a deep parse ends the child, not the server
	debug.SetMemoryLimit(childMemory / 2)
	limitAddressSpace()
	go watchMemory(childMemory) // it ends with the process it guards
	data, err := io.ReadAll(io.LimitReader(os.Stdin, MaxFileBytes+1))
	if err != nil || len(data) > MaxFileBytes {
		return exitNotText
	}
	text, err := parseChild(kind, data)
	switch {
	case errors.Is(err, cerrors.ErrTooLarge):
		return exitTooLarge
	case err != nil:
		return exitNotText
	}
	if _, err := io.WriteString(os.Stdout, text); err != nil {
		return exitNotText
	}
	return 0
}

// parseChild returns the text of a document of the given kind, parsed with the same guard as the parent uses for the
// in-process parsers.
func parseChild(kind childKind, data []byte) (string, error) {
	return guarded(func() (string, error) {
		out := &sink{}
		var err error
		if kind == kindPDF {
			err = readPDF(context.Background(), data, out)
		} else {
			err = readDocx(context.Background(), data, out)
		}
		if err != nil {
			return "", err
		}
		return out.result()
	})
}

// watchMemory exits the process once the runtime maps more than limit bytes.
func watchMemory(limit uint64) {
	sample := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	for range time.Tick(10 * time.Millisecond) {
		metrics.Read(sample)
		if sample[0].Value.Uint64() > limit {
			os.Exit(exitMemory)
		}
	}
}
