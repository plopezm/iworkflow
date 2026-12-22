package irelay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay/pty"
)

// exitingSession is a program that exits while the master's input is written. The write fails first, as it does once the
// pseudo terminal is gone, and Wait returns the exit code only once reaped is closed: the reap lags the exit, as it does on
// a busy node.
type exitingSession struct {
	writeFailed chan struct{}
	reaped      chan struct{}
	exitCode    int
}

var _ pty.Session = (*exitingSession)(nil)

func (s *exitingSession) Start(pty.StartOptions) error { return nil }

func (s *exitingSession) Read([]byte) (int, error) { return 0, io.EOF }

// Write fails the way a pseudo terminal of an exited program does. The test sends one input frame, so it closes once.
func (s *exitingSession) Write([]byte) (int, error) {
	close(s.writeFailed)
	return 0, errors.New("write: input/output error")
}

func (s *exitingSession) Close() error { return nil }

func (s *exitingSession) Resize(int, int) error { return nil }

func (s *exitingSession) Wait() (int, error) {
	<-s.reaped
	return s.exitCode, nil
}

// terminalServer serves the terminal route of a node whose programs are the given session, over plain HTTP. The
// folder "ws" is inside the roots.
func terminalServer(t *testing.T, newSession func() pty.Session) string {
	t.Helper()
	root := realDir(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws"), 0o750))
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	handler := NewTerminalHandler(roots, discardLogger())
	handler.newSession = newSession
	mux := http.NewServeMux()
	handler.Mount(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// A write that fails because the program exited, before its exit is reaped, is the normal end of the session: the exit code
// still reaches the master, and the stream does not end as a refusal.
func TestTerminalReportsTheExitCodeWhenAWriteFailsBeforeTheExitIsReaped(t *testing.T) {
	session := &exitingSession{writeFailed: make(chan struct{}), reaped: make(chan struct{}), exitCode: 3}
	go func() {
		<-session.writeFailed
		time.Sleep(50 * time.Millisecond) // the reap lags the failed write
		close(session.reaped)
	}()
	url := terminalServer(t, func() pty.Session { return session })
	open := openFrame(t, relayproto.TerminalOpen{Path: "ws", Name: "sh", Rows: 24, Cols: 80})
	input := frameBytes(t, relayproto.FrameInput, []byte("x"))

	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+relayproto.TerminalPath, reader)
	require.NoError(t, err)
	req.Header.Set("Relay-Protocol-Version", currentVersion())
	req.Header.Set("Content-Type", "application/octet-stream")
	go func() {
		_, _ = writer.Write(open)  //nolint:errcheck // a refused stream closes the pipe under it
		_, _ = writer.Write(input) //nolint:errcheck // a refused stream closes the pipe under it
	}()
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 3, readUntilExit(t, resp.Body).Code)
}
