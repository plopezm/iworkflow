package mcp

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// inFolder is the run of a local server that starts in folder and refuses no directory.
func inFolder(folder string) outbound.MCPRun {
	return outbound.MCPRun{Folder: folder}
}

// realDir is dir with its links resolved: the form the refused directories are given in.
func realDir(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return real
}

// copyTestBinary copies the test binary, which runs the fake server, into dir under name, so a command can be placed in a chosen
// directory.
func copyTestBinary(t *testing.T, dir string, name string) string {
	t.Helper()
	source, err := os.Open(os.Args[0])
	require.NoError(t, err)
	defer func() { _ = source.Close() }()
	target := filepath.Join(dir, name)
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	require.NoError(t, err)
	_, err = io.Copy(out, source)
	require.NoError(t, err)
	require.NoError(t, out.Close())
	return target
}

// fakeCommandServer is a local server whose command is command, running the fake server.
func fakeCommandServer(t *testing.T, command string) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer("mcp_fake", "b1", models.MCPServerSpec{
		Name: "Fake", Kind: models.MCPLocal, Enabled: true, Command: command,
		Env: []models.MCPEnvVar{{Name: fakeServerEnv, Value: "stdio"}},
	})
	require.NoError(t, err)
	return server
}

func TestLocalCommandInsideARefusedDirectoryIsNotStarted(t *testing.T) {
	refused := realDir(t, t.TempDir())
	binary := copyTestBinary(t, refused, "fake-mcp")
	run := outbound.MCPRun{Folder: t.TempDir(), Refused: []string{refused}}

	_, err := NewClient().CallTool(context.Background(), fakeCommandServer(t, binary), run, "echo", []byte(`{"text":"hi"}`))
	require.ErrorIs(t, err, errRefusedCommand)
}

func TestLocalCommandReachedThroughALinkIntoARefusedDirectoryIsNotStarted(t *testing.T) {
	refused := realDir(t, t.TempDir())
	binary := copyTestBinary(t, refused, "fake-mcp")
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(binary, link))
	run := outbound.MCPRun{Folder: t.TempDir(), Refused: []string{refused}}

	_, err := NewClient().ListTools(context.Background(), fakeCommandServer(t, link), run)
	require.ErrorIs(t, err, errRefusedCommand, "the command is judged by the file it runs, not by the name it is given")
}

func TestLocalCommandFoundOnThePathInsideARefusedDirectoryIsNotStarted(t *testing.T) {
	refused := realDir(t, t.TempDir())
	copyTestBinary(t, refused, "fake-mcp-on-path")
	t.Setenv("PATH", refused+string(os.PathListSeparator)+os.Getenv("PATH"))
	run := outbound.MCPRun{Folder: t.TempDir(), Refused: []string{refused}}

	_, err := NewClient().ListTools(context.Background(), fakeCommandServer(t, "fake-mcp-on-path"), run)
	require.ErrorIs(t, err, errRefusedCommand)
}

// The bot could point a link of its own at any program, so a command named by a link in a refused directory is not started.
func TestLocalCommandLinkedFromARefusedDirectoryIsNotStarted(t *testing.T) {
	refused := realDir(t, t.TempDir())
	link := filepath.Join(refused, "fake-mcp")
	require.NoError(t, os.Symlink(os.Args[0], link))
	run := outbound.MCPRun{Folder: t.TempDir(), Refused: []string{refused}}

	_, err := NewClient().ListTools(context.Background(), fakeCommandServer(t, link), run)
	require.ErrorIs(t, err, errRefusedCommand)
}

// A link elsewhere is started by its own path, not by its target: a Python environment's interpreter is such a link.
func TestLocalCommandStartsFromThePathItIsNamedBy(t *testing.T) {
	link := filepath.Join(realDir(t, t.TempDir()), "python")
	require.NoError(t, os.Symlink(os.Args[0], link))

	program, err := resolveLocalCommand(link, []string{t.TempDir()})
	require.NoError(t, err)
	assert.Equal(t, link, program)

	out, err := NewClient().CallTool(context.Background(), fakeCommandServer(t, link), outbound.MCPRun{Folder: t.TempDir()}, "echo", []byte(`{"text":"hi"}`))
	require.NoError(t, err)
	assert.Equal(t, "hi", out)
}

func TestLocalServerWithoutItsFolderIsNotStarted(t *testing.T) {
	_, err := NewClient().ListTools(context.Background(), localServer(t, "mcp_fake"), outbound.MCPRun{})
	require.Error(t, err)
}

// A folder link or a link hop inside a refused directory is the bot's to change, wherever it ends.
func TestLocalCommandPassingThroughARefusedDirectoryIsNotStarted(t *testing.T) {
	refused := realDir(t, t.TempDir())
	outside := realDir(t, t.TempDir())
	binary := copyTestBinary(t, outside, "fake-mcp")
	require.NoError(t, os.Symlink(outside, filepath.Join(refused, "tools")))
	require.NoError(t, os.Symlink(binary, filepath.Join(refused, "hop")))
	require.NoError(t, os.Symlink(filepath.Join(refused, "hop"), filepath.Join(outside, "chain")))
	require.NoError(t, os.Symlink(filepath.Join(refused, "tools", "fake-mcp"), filepath.Join(outside, "through")))

	for _, command := range []string{
		filepath.Join(refused, "tools", "fake-mcp"),
		filepath.Join(outside, "chain"),
		filepath.Join(outside, "through"),
	} {
		_, err := resolveLocalCommand(command, []string{refused})
		assert.ErrorIs(t, err, errRefusedCommand, command)
	}
}

// A relative command is never run, even when a file of that name is an executable in the app's working directory. A stored server
// with such a command is listed, and its launch is refused here.
func TestRelativeCommandIsRefusedEvenWhenItExists(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "server"), []byte("#!/bin/sh\n"), 0o700))
	t.Chdir(dir)

	_, err := resolveLocalCommand("./server", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "relative")
}
