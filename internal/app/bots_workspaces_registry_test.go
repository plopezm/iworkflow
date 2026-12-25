package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// initRepo makes a git repository in dir, or skips the test when git is not installed.
func initRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	out, err := exec.Command("git", "init", "-q", dir).CombinedOutput()
	require.NoError(t, err, string(out))
}

// The registry resolves a folder to the real root of its repository, so the policy judges the folder that will be registered.
func TestBotWorkspaceRegistryResolvesTheRepositoryRoot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	initRepo(t, root)
	sub := filepath.Join(root, "sub")
	require.NoError(t, os.MkdirAll(sub, 0o755))

	registry := &botWorkspaceRegistry{}
	got, err := registry.ResolveRoot(context.Background(), sub)
	require.NoError(t, err)
	assert.Equal(t, root, got)
}

// A folder that is missing, relative, or outside any repository is refused, and nothing is changed.
func TestBotWorkspaceRegistryRefusesAFolderThatIsNoRepository(t *testing.T) {
	plain := t.TempDir()
	registry := &botWorkspaceRegistry{}
	ctx := context.Background()

	_, err := registry.ResolveRoot(ctx, plain)
	assert.Error(t, err, "a plain folder is not a repository")
	_, err = registry.ResolveRoot(ctx, filepath.Join(plain, "missing"))
	assert.Error(t, err, "a missing folder")
	_, err = registry.ResolveRoot(ctx, "relative/path")
	assert.Error(t, err, "a relative path")
	_, err = os.Stat(filepath.Join(plain, ".git"))
	assert.True(t, os.IsNotExist(err), "resolving never initializes a repository")
}
