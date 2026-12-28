package db_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
)

// The database holds the secrets of the integrations, so its files are readable by the owner only. Windows has no such mode
// bits, so the check does not run there.
const ownerOnly os.FileMode = 0o600

func skipWithoutUnixModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not owner-only on Windows")
	}
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info.Mode().Perm()
}

func TestOpenCreatesTheDatabaseFileOwnerOnly(t *testing.T) {
	skipWithoutUnixModes(t)
	path := filepath.Join(t.TempDir(), "app.db")

	handle, err := db.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })

	assert.Equal(t, ownerOnly, modeOf(t, path))
}

func TestOpenRestrictsAnExistingDatabaseFile(t *testing.T) {
	skipWithoutUnixModes(t)
	path := filepath.Join(t.TempDir(), "app.db")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, os.Chmod(path, 0o644))

	handle, err := db.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })

	assert.Equal(t, ownerOnly, modeOf(t, path))
}

func TestOpenKeepsTheWriteAheadFilesOwnerOnly(t *testing.T) {
	skipWithoutUnixModes(t)
	path := filepath.Join(t.TempDir(), "app.db")

	handle, err := db.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	_, err = handle.Exec("CREATE TABLE probe (x INTEGER)")
	require.NoError(t, err)
	_, err = handle.Exec("INSERT INTO probe VALUES (1)")
	require.NoError(t, err)

	for _, name := range []string{path + "-wal", path + "-shm"} {
		require.FileExists(t, name)
		assert.Equal(t, ownerOnly, modeOf(t, name), filepath.Base(name))
	}
}

// A write-ahead file that already exists with a looser mode is restricted when the database is opened again.
func TestOpenRestrictsAnExistingWriteAheadFile(t *testing.T) {
	skipWithoutUnixModes(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")
	first, err := db.Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = first.Close() })
	_, err = first.Exec("CREATE TABLE probe (x INTEGER)")
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path+"-wal", 0o644))

	second, err := db.Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = second.Close() })

	assert.Equal(t, ownerOnly, modeOf(t, path+"-wal"))
}

// An in-memory database has no file: opening it creates nothing on disk.
func TestOpenInMemoryCreatesNoFile(t *testing.T) {
	handle, err := db.Open(context.Background(), ":memory:")
	require.NoError(t, err)
	require.NoError(t, handle.Close())

	_, err = os.Stat(":memory:")
	assert.ErrorIs(t, err, fs.ErrNotExist)
}
