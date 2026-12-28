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

const (
	// childEnv marks a child: it reads a PDF on stdin, writes its text to stdout and exits in init.
	childEnv                              = "IWF_DOCTEXT_PDF_CHILD"
	pdfTimeout                            = 20 * time.Second
	childMemory                           = 512 << 20 // Linux data limit and watchdog ceiling
	exitTooLarge, exitNotText, exitMemory = 3, 4, 5
)

var pdfSlots = make(chan struct{}, 2) // one token per PDF child that runs at once

func init() {
	if os.Getenv(childEnv) != "" {
		os.Exit(runPDFChild())
	}
}

// extractPDFIsolated reads a PDF's text in a child process of this binary, so a crash, runaway allocation or hang ends
// the child, not the server. The child gets only its marker; its stderr is discarded.
func extractPDFIsolated(ctx context.Context, data []byte, timeout time.Duration) (string, error) {
	select {
	case pdfSlots <- struct{}{}:
		defer func() { <-pdfSlots }()
	case <-ctx.Done():
		return "", fmt.Errorf("request stopped: %w", ctx.Err())
	}
	exe, err := os.Executable()
	if err != nil {
		return "", notText("the PDF reader is unavailable")
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := &capWriter{limit: models.MaxTextBytes, cancel: cancel}
	cmd := exec.CommandContext(runCtx, exe)
	cmd.Env = []string{childEnv + "=1"}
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
	case runErr != nil:
		return "", notText("the document could not be read")
	case out.buf.Len() == 0:
		return "", notText("the document has no text")
	}
	return out.buf.String(), nil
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

// runPDFChild reads a PDF from stdin, writes its text to stdout and returns the exit code.
func runPDFChild() int {
	debug.SetMaxStack(64 << 20) // a deep parse ends the child, not the server
	debug.SetMemoryLimit(childMemory / 2)
	limitAddressSpace()
	go watchMemory(childMemory) // it ends with the process it guards
	data, err := io.ReadAll(io.LimitReader(os.Stdin, MaxFileBytes+1))
	if err != nil || len(data) > MaxFileBytes {
		return exitNotText
	}
	text, err := guarded(func() (string, error) {
		out := &sink{}
		if err := readPDF(context.Background(), data, out); err != nil {
			return "", err
		}
		return out.result()
	})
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
