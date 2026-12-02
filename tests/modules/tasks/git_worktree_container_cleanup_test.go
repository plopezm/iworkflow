package tasks_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// A container holding a leftover file and an empty subfolder is removed whole once its repositories are gone.
func TestRemoveContainerDeletesLeftoversAndEmptySubfoldersInsideTheRoot(t *testing.T) {
	adapter, root := newAdapter(t)
	container := filepath.Join(root, "demo", "1234-feature")
	require.NoError(t, os.MkdirAll(filepath.Join(container, "empty-sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(container, "left-over.txt"), []byte("x"), 0o644))

	require.NoError(t, adapter.RemoveContainer(bg(), container))

	assert.NoDirExists(t, container)
}

// A link inside the container is removed as a link: the removal never follows it, so its target survives.
func TestRemoveContainerRemovesALinkInsideWithoutFollowingIt(t *testing.T) {
	adapter, root := newAdapter(t)
	container := filepath.Join(root, "demo", "1234-feature")
	outside := realDir(t, t.TempDir())
	require.NoError(t, os.MkdirAll(container, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("x"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(container, "link")))

	require.NoError(t, adapter.RemoveContainer(bg(), container))

	assert.NoDirExists(t, container)
	assert.FileExists(t, filepath.Join(outside, "keep.txt"))
}

// Only a real folder inside the root is removed: a symbolic link (even one to a folder outside), a regular file and a
// path outside the root are refused and left in place. A missing folder is not an error.
func TestRemoveContainerRefusesLinksFilesAndOutsidePaths(t *testing.T) {
	adapter, root := newAdapter(t)
	outside := realDir(t, t.TempDir())
	link := filepath.Join(root, "demo", "link")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "demo"), 0o755))
	require.NoError(t, os.Symlink(outside, link))
	file := filepath.Join(root, "demo", "file.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))

	assert.ErrorIs(t, adapter.RemoveContainer(bg(), link), werrors.UnsafeWorktreePath(""))
	assert.ErrorIs(t, adapter.RemoveContainer(bg(), file), werrors.UnsafeWorktreePath(""))
	assert.ErrorIs(t, adapter.RemoveContainer(bg(), outside), werrors.UnsafeWorktreePath(""))
	assert.DirExists(t, outside)
	assert.FileExists(t, file)
	_, err := os.Lstat(link)
	assert.NoError(t, err, "the link itself is still there")
	require.NoError(t, adapter.RemoveContainer(bg(), filepath.Join(root, "demo", "missing")))
}
