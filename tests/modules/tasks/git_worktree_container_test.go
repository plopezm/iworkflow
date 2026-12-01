package tasks_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// A container is removed once its repositories are gone: an empty folder inside the root is deleted.
func TestRemoveContainerDeletesAnEmptyFolderInsideTheRoot(t *testing.T) {
	adapter, root := newAdapter(t)
	container := filepath.Join(root, "demo", "1234-feature")
	require.NoError(t, os.MkdirAll(container, 0o755))

	require.NoError(t, adapter.RemoveContainer(bg(), container))

	assert.NoDirExists(t, container)
}

// A container that still holds leftovers (launch settings and pre-start hooks write there) is removed with them: every
// repository is already gone when the container is removed.
func TestRemoveContainerDeletesANonEmptyFolderInsideTheRoot(t *testing.T) {
	adapter, root := newAdapter(t)
	container := filepath.Join(root, "demo", "1234-feature")
	require.NoError(t, os.MkdirAll(container, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(container, "left-over.txt"), []byte("x"), 0o644))

	require.NoError(t, adapter.RemoveContainer(bg(), container))

	assert.NoDirExists(t, container)
}

// A container that is already gone is not an error: the removal is idempotent.
func TestRemoveContainerIgnoresAMissingFolder(t *testing.T) {
	adapter, root := newAdapter(t)

	require.NoError(t, adapter.RemoveContainer(bg(), filepath.Join(root, "demo", "missing")))
}

// Containment: a folder outside the managed root, and the root itself, are never removed.
func TestRemoveContainerRefusesFoldersOutsideTheRoot(t *testing.T) {
	adapter, root := newAdapter(t)
	outside := realDir(t, t.TempDir())

	assert.ErrorIs(t, adapter.RemoveContainer(bg(), outside), werrors.UnsafeWorktreePath(""))
	assert.ErrorIs(t, adapter.RemoveContainer(bg(), root), werrors.UnsafeWorktreePath(""))
	assert.DirExists(t, outside)
	assert.DirExists(t, root)
}
