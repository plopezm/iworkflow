package db

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SQLite can remove a side file between the stat and the chmod: the chmod then reports not-exist, which is success.
func TestRestrictIfPresentTreatsAFileRemovedBeforeTheChmodAsRestricted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db-wal")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	removed := func(name string, _ fs.FileMode) error {
		return &fs.PathError{Op: "chmod", Path: name, Err: fs.ErrNotExist}
	}
	assert.NoError(t, restrictIfPresent(path, removed))
}

// Any other chmod failure is still reported.
func TestRestrictIfPresentReportsOtherChmodFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db-wal")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	denied := func(name string, _ fs.FileMode) error {
		return &fs.PathError{Op: "chmod", Path: name, Err: fs.ErrPermission}
	}
	assert.ErrorIs(t, restrictIfPresent(path, denied), fs.ErrPermission)
}
