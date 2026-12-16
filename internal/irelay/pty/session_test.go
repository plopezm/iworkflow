//go:build !windows

package pty

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const readTimeout time.Duration = 5 * time.Second

// readUntil reads from the session until want shows up in the output. A stalled read is reported as a failure
// instead of hanging; the reader goroutine ends when the test closes the session (see the Cleanup in each test).
func readUntil(t *testing.T, s Session, want string) string {
	t.Helper()
	var out bytes.Buffer
	var readErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 256)
		for !strings.Contains(out.String(), want) {
			n, err := s.Read(buf)
			out.Write(buf[:n])
			if err != nil {
				readErr = err
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(readTimeout):
		t.Fatalf("timed out waiting for %q; output so far: %q", want, out.String())
	}
	require.NoError(t, readErr, "output so far: %q", out.String())
	return out.String()
}

func requireProgram(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("%s is not installed: %v", name, err)
	}
}

func newSession(t *testing.T) Session {
	t.Helper()
	s := NewSession()
	t.Cleanup(func() {
		assert.NoError(t, s.Close())
	})
	return s
}

func TestSessionRunsAProgramAndReportsItsExitCode(t *testing.T) {
	requireProgram(t, "sh")
	s := newSession(t)

	require.NoError(t, s.Start(StartOptions{Name: "sh", Args: []string{"-c", "printf hello; exit 3"}, Rows: 24, Cols: 80}))
	out := readUntil(t, s, "hello")
	code, err := s.Wait()

	require.NoError(t, err)
	assert.Equal(t, 3, code)
	assert.Contains(t, out, "hello")
}

func TestSessionWritesToTheProgramAndReadsItsEcho(t *testing.T) {
	requireProgram(t, "cat")
	s := newSession(t)
	require.NoError(t, s.Start(StartOptions{Name: "cat", Rows: 24, Cols: 80}))

	n, err := s.Write([]byte("ping\n"))

	require.NoError(t, err)
	assert.Equal(t, len("ping\n"), n)
	readUntil(t, s, "ping")
}

func TestSessionResizeIsSeenByTheProgram(t *testing.T) {
	requireProgram(t, "sh")
	requireProgram(t, "stty")
	s := newSession(t)
	require.NoError(t, s.Start(StartOptions{Name: "sh", Args: []string{"-c", "read line; stty size"}, Rows: 24, Cols: 80}))

	require.NoError(t, s.Resize(30, 90))
	_, err := s.Write([]byte("go\n"))
	require.NoError(t, err)
	out := readUntil(t, s, "30 90")
	code, err := s.Wait()

	require.NoError(t, err)
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "30 90")
}

func TestSessionCloseStopsTheProgramAndReleasesThePTY(t *testing.T) {
	requireProgram(t, "cat")
	s := NewSession()
	require.NoError(t, s.Start(StartOptions{Name: "cat", Rows: 24, Cols: 80}))

	require.NoError(t, s.Close())

	_, err := s.Read(make([]byte, 16))
	assert.Error(t, err, "reads after Close must fail instead of blocking")
	assert.NoError(t, s.Close(), "a second Close is a no-op")
}

func TestSessionRejectsUseBeforeStartAndDoubleStart(t *testing.T) {
	requireProgram(t, "sh")
	s := newSession(t)

	_, readErr := s.Read(make([]byte, 1))
	assert.ErrorIs(t, readErr, ErrNotStarted)
	assert.ErrorIs(t, s.Resize(1, 1), ErrNotStarted)

	require.NoError(t, s.Start(StartOptions{Name: "sh", Args: []string{"-c", "exit 0"}, Rows: 24, Cols: 80}))
	assert.ErrorIs(t, s.Start(StartOptions{Name: "sh", Rows: 24, Cols: 80}), ErrAlreadyStarted)
}

func TestSessionStartFailsForAMissingProgram(t *testing.T) {
	s := newSession(t)

	err := s.Start(StartOptions{Name: "/definitely/not/a/program-irelay", Rows: 24, Cols: 80})

	require.Error(t, err)
}
