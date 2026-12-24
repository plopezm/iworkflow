package guard_test

import (
	"os"
	"path/filepath"
	"testing"

	"iworkflow/internal/core/guard"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeDir returns a fresh directory whose path is already resolved, so comparisons with resolved paths hold.
func writeDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// dirNames lists the entries of dir, sorted by name.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// permOf returns the permission bits of path.
func permOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info.Mode().Perm()
}

func TestWriteFileAtomicCreatesParentsInsideRoot(t *testing.T) {
	root := writeDir(t)
	require.NoError(t, guard.WriteFileAtomic(root, "a/b/c.txt", []byte("hi"), 0o644))
	got, err := os.ReadFile(filepath.Join(root, "a", "b", "c.txt"))
	require.NoError(t, err)
	assert.Equal(t, "hi", string(got))
	assert.Equal(t, os.FileMode(0o644), permOf(t, filepath.Join(root, "a", "b", "c.txt")))
	assert.Equal(t, []string{"c.txt"}, dirNames(t, filepath.Join(root, "a", "b")), "no temporary file is left behind")
}

func TestWriteFileAtomicReplacesAnExistingFileAndKeepsItsMode(t *testing.T) {
	root := writeDir(t)
	path := filepath.Join(root, "f.txt")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	require.NoError(t, guard.WriteFileAtomic(root, "f.txt", []byte("new"), 0o644))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
	assert.Equal(t, os.FileMode(0o600), permOf(t, path), "an existing file keeps its mode")
}

func TestWriteFileAtomicRefusesPathsOutsideRoot(t *testing.T) {
	root := writeDir(t)
	outside := writeDir(t)
	err := guard.WriteFileAtomic(root, filepath.Join(outside, "x.txt"), []byte("x"), 0o644)
	require.ErrorIs(t, err, guard.ErrOutsideRoot)
	assert.Empty(t, dirNames(t, outside))

	err = guard.WriteFileAtomic(root, "../escape.txt", []byte("x"), 0o644)
	require.ErrorIs(t, err, guard.ErrOutsideRoot)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(root), "escape.txt"))
}

func TestWriteFileAtomicDoesNotFollowASymlinkLeafOutsideRoot(t *testing.T) {
	root := writeDir(t)
	outside := writeDir(t)
	victim := filepath.Join(outside, "victim.txt")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o644))
	require.NoError(t, os.Symlink(victim, filepath.Join(root, "leak")))

	err := guard.WriteFileAtomic(root, "leak", []byte("evil"), 0o644)
	require.ErrorIs(t, err, guard.ErrOutsideRoot)
	got, err := os.ReadFile(victim)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(got))
}

func TestWriteFileAtomicRefusesASymlinkedDirectoryThatEscapes(t *testing.T) {
	root := writeDir(t)
	outside := writeDir(t)
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "d")))

	err := guard.WriteFileAtomic(root, "d/new.txt", []byte("x"), 0o644)
	require.ErrorIs(t, err, guard.ErrOutsideRoot)
	assert.Empty(t, dirNames(t, outside))
}

func TestWriteFileAtomicLeavesNoPartialFileWhenItFails(t *testing.T) {
	root := writeDir(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, "dir"), 0o755))

	err := guard.WriteFileAtomic(root, "dir", []byte("data"), 0o644)
	require.Error(t, err, "a directory cannot be replaced by a file")
	assert.Equal(t, []string{"dir"}, dirNames(t, root), "a failed write leaves no temporary file behind")
}

func TestRealPathResolvesWithoutJudgingContainment(t *testing.T) {
	root := writeDir(t)
	outside := writeDir(t)
	victim := filepath.Join(outside, "v.txt")
	require.NoError(t, os.WriteFile(victim, nil, 0o644))
	require.NoError(t, os.Symlink(victim, filepath.Join(root, "link")))

	got, err := guard.RealPath(root, "link")
	require.NoError(t, err)
	assert.Equal(t, victim, got)

	missing := filepath.Join(outside, "new.txt")
	got, err = guard.RealPath(root, missing)
	require.NoError(t, err)
	assert.Equal(t, missing, got)
}

func TestOpenGrantedReadsTheResolvedFileOutsideRoot(t *testing.T) {
	root := writeDir(t)
	outside := writeDir(t)
	granted := filepath.Join(outside, "granted.txt")
	require.NoError(t, os.WriteFile(granted, []byte("granted"), 0o644))
	require.NoError(t, os.Symlink(granted, filepath.Join(root, "via-link")))

	real, err := guard.RealPath(root, "via-link")
	require.NoError(t, err)
	file, err := guard.OpenGranted(real, os.O_RDONLY, 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	buf := make([]byte, 16)
	n, err := file.Read(buf)
	require.NoError(t, err)
	assert.Equal(t, "granted", string(buf[:n]))
}

func TestOpenGrantedRefusesDirectoriesAndRelativePaths(t *testing.T) {
	outside := writeDir(t)
	_, err := guard.OpenGranted(outside, os.O_RDONLY, 0)
	require.ErrorIs(t, err, guard.ErrInvalidPath, "a granted path must be a regular file")

	_, err = guard.OpenGranted("relative.txt", os.O_RDONLY, 0)
	require.ErrorIs(t, err, guard.ErrInvalidPath)
}

func TestWriteGrantedReplacesOnlyTheGrantedFile(t *testing.T) {
	outside := writeDir(t)
	granted := filepath.Join(outside, "granted.txt")
	sibling := filepath.Join(outside, "sibling.txt")
	require.NoError(t, os.WriteFile(granted, []byte("old"), 0o644))
	require.NoError(t, os.WriteFile(sibling, []byte("keep"), 0o644))

	require.NoError(t, guard.WriteGranted(granted, []byte("new"), 0o644))

	got, err := os.ReadFile(granted)
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
	got, err = os.ReadFile(sibling)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(got), "a sibling of the granted file is not touched")
	assert.Equal(t, []string{"granted.txt", "sibling.txt"}, dirNames(t, outside), "no temporary file is left behind")
}

func TestWriteGrantedRefusesMissingParentAndRelativePaths(t *testing.T) {
	outside := writeDir(t)
	require.Error(t, guard.WriteGranted(filepath.Join(outside, "nodir", "x.txt"), []byte("x"), 0o644))
	require.ErrorIs(t, guard.WriteGranted("x.txt", []byte("x"), 0o644), guard.ErrInvalidPath)
}
