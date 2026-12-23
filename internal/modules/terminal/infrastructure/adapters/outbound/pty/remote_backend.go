package pty

import (
	"io"
	"os"
	"sync"

	"iworkflow/internal/modules/terminal/domain/models"
)

// RemoteStream is a program that runs on another PC, as the terminal stream of an irelay node delivers it. Its output is
// read until it ends, its input is written, its window size is set, and its exit code is known once its output has ended.
type RemoteStream interface {
	io.ReadWriteCloser
	Resize(rows int, cols int) error
	ExitCode() (int, bool)
}

// remoteBackend is the backend of a session whose program runs on a node. It has no process on this PC: pid is 0, so the
// process-tree helpers never see it, and closing it closes the stream, which stops the program on the node.
type remoteBackend struct {
	stream RemoteStream
	// ended is closed once the output has ended, with an exit code or without one. code is set before that.
	ended   chan struct{}
	endOnce sync.Once
	code    *int32
}

var _ backend = (*remoteBackend)(nil)

var _ exitReporter = (*remoteBackend)(nil)

func newRemoteBackend(stream RemoteStream) *remoteBackend {
	return &remoteBackend{stream: stream, ended: make(chan struct{})}
}

// Read reads the output of the program. The read that reports the end of the output records the node's exit code, if the
// node sent one; a stream that dropped before the exit leaves the code unknown.
func (b *remoteBackend) Read(p []byte) (int, error) {
	n, err := b.stream.Read(p)
	if err != nil {
		b.finish()
	}
	return n, err //nolint:wrapcheck // the stream's io error is the reader's end of output
}

// finish records the exit code, if any, and reports the end of the output. It runs once, on the pump's read.
func (b *remoteBackend) finish() {
	b.endOnce.Do(func() {
		if code, exited := b.stream.ExitCode(); exited {
			exitCode := int32(code) //nolint:gosec // an exit code of a program fits in 32 bits
			b.code = &exitCode
		}
		close(b.ended)
	})
}

// Write sends input to the program on the node.
func (b *remoteBackend) Write(p []byte) (int, error) {
	return b.stream.Write(p) //nolint:wrapcheck // the stream reports its own errors
}

// Close ends the stream, which stops the program on the node. It is safe to call more than once.
func (b *remoteBackend) Close() error {
	return b.stream.Close() //nolint:wrapcheck // the stream reports its own errors
}

// setSize sends the window size to the program on the node.
func (b *remoteBackend) setSize(size models.TerminalSize) error {
	return b.stream.Resize(int(size.Rows), int(size.Cols)) //nolint:wrapcheck // the stream reports its own errors
}

// pid is 0: the program is not a process of this PC.
func (b *remoteBackend) pid() int {
	return 0
}

// kill ends the stream, which is how a program on a node is stopped.
func (b *remoteBackend) kill() error {
	return b.stream.Close() //nolint:wrapcheck // the stream reports its own errors
}

// wait blocks until the output has ended. A program on a node has no process state, so it is nil.
func (b *remoteBackend) wait() (*os.ProcessState, error) {
	<-b.ended
	return nil, nil
}

// exitCode returns the exit code the node reported, nil when it reported none. It is read after wait returned.
func (b *remoteBackend) exitCode() *int32 {
	return b.code
}
