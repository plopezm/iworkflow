package pty

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	"iworkflow/internal/modules/terminal/domain/models"
)

// fakeRemoteStream stands in for a terminal stream of a node: the test feeds it output, ends it with an exit code or
// drops it, and records the input, the window sizes and the close it receives.
type fakeRemoteStream struct {
	output   chan []byte
	closed   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	written  []byte
	sizes    [][2]int
	exitCode int
	exited   bool
}

func newFakeRemoteStream() *fakeRemoteStream {
	return &fakeRemoteStream{output: make(chan []byte, 8), closed: make(chan struct{})}
}

// Read returns the next output chunk. When the output ends it reports io.EOF with the exit code set; when the stream is
// closed first it reports an error and no exit code.
func (s *fakeRemoteStream) Read(p []byte) (int, error) {
	select {
	case chunk, ok := <-s.output:
		if !ok {
			s.mu.Lock()
			s.exited = true
			s.mu.Unlock()
			return 0, io.EOF
		}
		return copy(p, chunk), nil
	case <-s.closed:
		return 0, io.ErrClosedPipe
	}
}

func (s *fakeRemoteStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, p...)
	return len(p), nil
}

func (s *fakeRemoteStream) Resize(rows int, cols int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sizes = append(s.sizes, [2]int{rows, cols})
	return nil
}

func (s *fakeRemoteStream) ExitCode() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode, s.exited
}

func (s *fakeRemoteStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *fakeRemoteStream) input() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.written)
}

func (s *fakeRemoteStream) windowSizes() [][2]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][2]int(nil), s.sizes...)
}

func (s *fakeRemoteStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

// A session adopted from a node behaves like a local one: its output reaches attachments, its input and window size go
// to the node, its exit code is reported to the observer, and it is listed as exited afterwards.
func TestAdoptedRemoteSessionBehavesLikeALocalOne(t *testing.T) {
	adapter := NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	type exit struct {
		id   models.TerminalSessionID
		code *int32
	}
	exits := make(chan exit, 1)
	adapter.SetExitObserver(func(id models.TerminalSessionID, code *int32) { exits <- exit{id: id, code: code} })
	stream := newFakeRemoteStream()
	stream.exitCode = 3

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := adapter.AdoptRemote(models.TerminalSession{WorkspaceName: "fix bug"}, stream)
	require.NoError(t, err)
	assert.Equal(t, models.TerminalStatusRunning, session.Status)
	assert.Equal(t, "fix bug", session.WorkspaceName)

	attachment, err := adapter.Attach(ctx, session.ID)
	require.NoError(t, err)
	defer attachment.Detach()
	stream.output <- []byte("ready")
	select {
	case chunk := <-attachment.Output:
		assert.Equal(t, "ready", string(chunk))
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the output of the remote program did not reach the attachment")
	}

	require.NoError(t, adapter.Write(ctx, session.ID, []byte("ls\n")))
	assert.Equal(t, "ls\n", stream.input())

	require.NoError(t, adapter.Resize(ctx, session.ID, models.TerminalSize{Cols: 100, Rows: 30}))
	assert.Equal(t, [][2]int{{30, 100}}, stream.windowSizes())

	close(stream.output)
	select {
	case got := <-exits:
		assert.Equal(t, session.ID, got.id)
		require.NotNil(t, got.code, "a program that exits reports its code")
		assert.Equal(t, int32(3), *got.code)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the exit of the remote program was not reported")
	}
	listed, err := adapter.List(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, models.TerminalStatusExited, listed[0].Status)
}

// Closing a remote session closes its stream, which stops the program on the node, and removes the session. A stream
// that drops before any exit reports no exit code.
func TestClosingARemoteSessionClosesItsStream(t *testing.T) {
	adapter := NewAdapter("", nil)
	t.Cleanup(func() { _ = adapter.Shutdown(context.Background()) })
	exits := make(chan *int32, 1)
	adapter.SetExitObserver(func(_ models.TerminalSessionID, code *int32) { exits <- code })
	stream := newFakeRemoteStream()
	session, err := adapter.AdoptRemote(models.TerminalSession{}, stream)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, adapter.Close(ctx, session.ID))

	assert.True(t, stream.isClosed(), "closing the session closes its stream")
	select {
	case code := <-exits:
		assert.Nil(t, code, "a stream dropped by the master has no exit code")
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the session was not reaped after it was closed")
	}
	_, err = adapter.Attach(ctx, session.ID)
	require.ErrorIs(t, err, terminalerrors.ErrSessionNotFound)
}
