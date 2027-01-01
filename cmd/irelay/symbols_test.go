package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// symbolRepo builds a git repository with the given files, staged, so the symbol index lists them.
func symbolRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	runSymbolGit(t, dir, "init")
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	runSymbolGit(t, dir, "add", "-A")
	return dir
}

// runSymbolGit runs git in dir and fails the test on error.
func runSymbolGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	output, err := exec.CommandContext(context.Background(), "git", full...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, output)
}

// The node's symbol index answers the declarations of the folder it is asked for, as the wire type.
func TestNodeSymbolIndexAnswersTheDeclarationsOfTheFolder(t *testing.T) {
	dir := symbolRepo(t, map[string]string{"main.go": "package app\n\nfunc Render() {}\n"})

	got, err := newNodeSymbolIndex(t.TempDir()).Search(context.Background(), dir, "rend", 5)

	require.NoError(t, err)
	assert.Equal(t, []relayproto.WorktreeSymbol{{Name: "Render", Kind: "function", Path: "main.go", Line: 3}}, got)
}

// A tracked folder replaced by a link to a folder outside the worktree is never read, so the node never answers a
// declaration of a file outside the folder it serves.
func TestNodeSymbolIndexNeverAnswersThroughALinkedFolder(t *testing.T) {
	dir := symbolRepo(t, map[string]string{"dir/y.go": "package dir\n\nfunc InsideDir() {}\n"})
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "y.go"), []byte("package out\n\nfunc OutsideSecret() {}\n"), 0o600))
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "dir")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "dir")))

	got, err := newNodeSymbolIndex(t.TempDir()).Search(context.Background(), dir, "OutsideSecret", 5)

	require.NoError(t, err)
	assert.Empty(t, got)
}

// A query the symbol model refuses is an error of the index, never a search.
func TestNodeSymbolIndexRefusesAnInvalidQuery(t *testing.T) {
	dir := symbolRepo(t, map[string]string{"main.go": "package app\n"})

	_, err := newNodeSymbolIndex(t.TempDir()).Search(context.Background(), dir, "   ", 5)

	require.Error(t, err)
}
