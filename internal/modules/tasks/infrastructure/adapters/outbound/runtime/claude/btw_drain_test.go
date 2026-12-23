package claude

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openPipeEnd returns the read end of a pipe whose write end is already closed, so it can be handed to awaitPipes.
func openPipeEnd(t *testing.T) *os.File {
	t.Helper()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return reader
}

// A read error of the stderr of a fork is logged: it does not fail the answer, which is decided by stdout and the exit,
// but it must not vanish either.
func TestAwaitPipesLogsAStderrReadErrorWithoutFailingTheStdoutRead(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	stdoutDone := make(chan error, 1)
	stdoutDone <- nil
	stderrDone := make(chan error, 1)
	stderrDone <- errors.New("stderr read broke")

	err := awaitPipes(time.Second,
		pipeDrain{done: stdoutDone, pipe: openPipeEnd(t)},
		pipeDrain{done: stderrDone, pipe: openPipeEnd(t)},
	)

	require.NoError(t, err)
	assert.Contains(t, logs.String(), "stderr read broke")
}
