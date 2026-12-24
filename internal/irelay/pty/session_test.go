//go:build !windows

package pty

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const readTimeout time.Duration = 5 * time.Second

// errReadTimeout reports that the wanted text did not show up before the timeout.
var errReadTimeout error = errors.New("timed out waiting for the output")

// syncBuffer holds the output of a session. The reader goroutine writes it while the caller may still read it after a
// timeout, so every access takes the lock.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// collectUntil reads from the session until want shows up in the output. When the timeout fires first it returns the
// output read so far and errReadTimeout while the reader goroutine may still be blocked in a read; the goroutine ends
// when the test closes the session (see newSession).
func collectUntil(s Session, want string, timeout time.Duration) (string, error) {
	var out syncBuffer
	var readErr error // written by the reader goroutine; read only after done is closed
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 256)
		for !strings.Contains(out.String(), want) {
			n, err := s.Read(buf)
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				readErr = writeErr
				return
			}
			if err != nil {
				readErr = err
				return
			}
		}
	}()
	select {
	case <-done:
		return out.String(), readErr
	case <-time.After(timeout):
		return out.String(), fmt.Errorf("%w: %q", errReadTimeout, want)
	}
}

// readUntil reads from the session until want shows up in the output. A stalled read is reported as a failure
// instead of hanging.
func readUntil(t *testing.T, s Session, want string) string {
	t.Helper()
	out, err := collectUntil(s, want, readTimeout)
	if errors.Is(err, errReadTimeout) {
		t.Fatalf("timed out waiting for %q; output so far: %q", want, out)
	}
	require.NoError(t, err, "output so far: %q", out)
	return out
}

// TestCollectUntilTimeoutIsRaceFreeWhileTheProgramKeepsWriting exercises the timeout branch while the reader goroutine
// is still writing: the output read at the timeout must not race with those writes (run with -race).
func TestCollectUntilTimeoutIsRaceFreeWhileTheProgramKeepsWriting(t *testing.T) {
	requireProgram(t, "sh")
	s := newSession(t)
	require.NoError(t, s.Start(StartOptions{Name: "sh", Args: []string{"-c", "while :; do printf x; done"}, Rows: 24, Cols: 80}))

	out, err := collectUntil(s, "never", 200*time.Millisecond)

	assert.ErrorIs(t, err, errReadTimeout)
	assert.NotEmpty(t, out)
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
