package irelay

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// terminalNode starts a node with one workspace folder for the terminal tests, and returns the folder's name.
func terminalNode(t *testing.T) (gitNode, string) {
	t.Helper()
	node := startGitNode(t)
	require.NoError(t, os.MkdirAll(node.worktree("ws/term"), 0o750))
	return node, "ws/term"
}

// readUntilContains reads the terminal until the output has want in it, or fails when the stream ends first.
func readUntilContains(t *testing.T, term *relayproto.Terminal, want string) string {
	t.Helper()
	var got strings.Builder
	buf := make([]byte, 1024)
	for !strings.Contains(got.String(), want) {
		n, err := term.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			require.Failf(t, "the stream ended before the expected output", "want %q, got %q: %v", want, got.String(), err)
		}
	}
	return got.String()
}

// readAll reads the terminal to its end and returns everything the program wrote.
func readAll(t *testing.T, term *relayproto.Terminal) string {
	t.Helper()
	var got strings.Builder
	buf := make([]byte, 1024)
	for {
		n, err := term.Read(buf)
		got.Write(buf[:n])
		if err != nil {
			require.ErrorIs(t, err, io.EOF)
			return got.String()
		}
	}
}

// The program runs in the folder of the request, its output and its input flow both ways, and its exit code is reported
// when it ends.
func TestTerminalRunsTheProgramInTheFolderAndStreamsBothWays(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder,
		Name: "sh",
		Args: []string{"-c", `pwd; printf ready; read line; printf 'got:%s' "$line"; exit 3`},
		Rows: 24,
		Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	first := readUntilContains(t, term, "ready")
	assert.Contains(t, first, filepath.Base(node.worktree(folder)), "the program starts in the requested folder")
	_, err = term.Write([]byte("hi\n"))
	require.NoError(t, err)
	rest := readAll(t, term)
	assert.Contains(t, first+rest, "got:hi", "the input reaches the program and its output comes back")

	code, exited := term.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 3, code)
}

// A resize sent by the master is the window size the program sees.
func TestTerminalResizeReachesTheProgram(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", `printf ready; read line; stty size`}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	readUntilContains(t, term, "ready")
	require.NoError(t, term.Resize(30, 100))
	_, err = term.Write([]byte("go\n"))
	require.NoError(t, err)
	assert.Contains(t, readAll(t, term), "30 100")
}

// A folder outside the roots, and a window size that is not usable, are refused before a program starts.
func TestTerminalRefusesWhatItMustNotRun(t *testing.T) {
	node, _ := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: "../escape", Name: "sh", Args: []string{"-c", "true"}, Rows: 24, Cols: 80,
	})
	var outside *relayproto.RemoteError
	require.True(t, errors.As(err, &outside), "got %v", err)
	assert.Equal(t, relayproto.CodeInvalidPath, outside.Code)

	_, err = relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: "ws/term", Name: "sh", Args: []string{"-c", "true"}, Rows: 0, Cols: 80,
	})
	var size *relayproto.RemoteError
	require.True(t, errors.As(err, &size), "got %v", err)
	assert.Equal(t, relayproto.CodeInvalidRequest, size.Code)
}

// Closing the master side stops the program on the node, so a dropped terminal does not leave a process behind.
func TestTerminalCloseStopsTheProgram(t *testing.T) {
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{
		Path: folder, Name: "sh", Args: []string{"-c", "printf ready; sleep 60"}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	readUntilContains(t, term, "ready")

	started := time.Now()
	require.NoError(t, term.Close())
	assert.Less(t, time.Since(started), 10*time.Second, "closing does not wait for the program to finish")
}

// A terminal request without a program starts the login shell of the node, the way a local terminal does, so the master
// never names a program that only exists on its own PC.
func TestTerminalWithoutAProgramStartsTheNodeLoginShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	node, folder := terminalNode(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	term, err := relayproto.OpenTerminal(ctx, node.client, node.url, relayproto.TerminalOpen{Path: folder, Rows: 24, Cols: 80})
	require.NoError(t, err)
	defer term.Close() //nolint:errcheck // the test ends here either way

	_, err = term.Write([]byte("printf ready; exit 4\n"))
	require.NoError(t, err)
	assert.Contains(t, readAll(t, term), "ready")
	code, exited := term.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 4, code)
}
