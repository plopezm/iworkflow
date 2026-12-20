package persistence

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"iworkflow/internal/core/db"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	memoryFileSuffix = ".db"
	memoryDirMode    = os.FileMode(0o700)
	memoryFileMode   = os.FileMode(0o600)
)

// memoryFileSideSuffixes are the SQLite files that sit next to a database file.
var memoryFileSideSuffixes = []string{"", "-wal", "-shm", "-journal"}

// MemoryStores keeps each bot's memory in its own SQLite file, <baseDir>/<bot id>.db, created with mode 0600 inside a
// folder with mode 0700. The bot id is validated before any path is built, and the resulting path must stay inside
// baseDir; a symbolic link in its place is refused, so nothing outside the folder is ever opened or removed.
type MemoryStores struct {
	baseDir string
}

var _ outbound.MemoryStores = (*MemoryStores)(nil)

// NewMemoryStores builds the adapter over the bots folder, which must be an absolute path. The folder itself is created
// on the first Open.
func NewMemoryStores(baseDir string) (*MemoryStores, error) {
	if !filepath.IsAbs(baseDir) {
		return nil, fmt.Errorf("%w: the bots folder %q must be an absolute path", berrors.ErrMemoryStorage, baseDir)
	}
	return &MemoryStores{baseDir: filepath.Clean(baseDir)}, nil
}

// Open returns the store of the bot, creating its file and migrating the schema if needed. The caller closes it.
func (s *MemoryStores) Open(ctx context.Context, botID string) (outbound.MemoryStore, error) {
	file, err := s.fileOf(botID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.baseDir, memoryDirMode); err != nil {
		return nil, storageError(fmt.Errorf("create the bots folder: %w", err))
	}
	if err := os.Chmod(s.baseDir, memoryDirMode); err != nil {
		return nil, storageError(fmt.Errorf("protect the bots folder: %w", err))
	}
	if err := prepareMemoryFile(file); err != nil {
		return nil, err
	}
	handle, err := db.Open(ctx, file)
	if err != nil {
		return nil, storageError(fmt.Errorf("open the memory of bot %s: %w", botID, err))
	}
	if err := MigrateMemorySchema(ctx, handle); err != nil {
		// The migration already failed: report that error, not the close of the handle.
		_ = handle.Close()
		return nil, storageError(fmt.Errorf("migrate the memory of bot %s: %w", botID, err))
	}
	return newMemoryStore(handle), nil
}

// Delete removes the file of the bot and its SQLite side files. A missing file is not an error.
func (s *MemoryStores) Delete(_ context.Context, botID string) error {
	file, err := s.fileOf(botID)
	if err != nil {
		return err
	}
	for _, suffix := range memoryFileSideSuffixes {
		if err := removeRegularFile(file + suffix); err != nil {
			return err
		}
	}
	return nil
}

// fileOf builds the file path of a bot. The id is checked first; the path is then checked to sit directly inside the
// bots folder, so the check holds even if the id rules change.
func (s *MemoryStores) fileOf(botID string) (string, error) {
	if err := models.ValidateID(botID); err != nil {
		return "", fmt.Errorf("memory file: %w", err)
	}
	name := botID + memoryFileSuffix
	file := filepath.Join(s.baseDir, name)
	if filepath.Dir(file) != s.baseDir || filepath.Base(file) != name {
		return "", fmt.Errorf("%w: the memory file of %q is outside the bots folder", berrors.ErrInvalidID, botID)
	}
	return file, nil
}

// prepareMemoryFile makes sure the file exists as a regular file with mode 0600, so SQLite's side files inherit that
// mode. The file is created with O_EXCL, so a link planted in between is never followed.
func prepareMemoryFile(file string) error {
	info, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		created, createErr := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, memoryFileMode)
		if createErr != nil {
			return storageError(fmt.Errorf("create the memory file: %w", createErr))
		}
		if closeErr := created.Close(); closeErr != nil {
			return storageError(fmt.Errorf("create the memory file: %w", closeErr))
		}
		return nil
	case err != nil:
		return storageError(fmt.Errorf("inspect the memory file: %w", err))
	case !info.Mode().IsRegular():
		return storageError(fmt.Errorf("%s is not a regular file; it is not opened", filepath.Base(file)))
	}
	if err := os.Chmod(file, memoryFileMode); err != nil {
		return storageError(fmt.Errorf("protect the memory file: %w", err))
	}
	return nil
}

// removeRegularFile removes a regular file, or does nothing when it is missing. A symbolic link is refused: removing it
// would act on a file the bots folder does not own.
func removeRegularFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return storageError(fmt.Errorf("inspect %s: %w", filepath.Base(path), err))
	}
	if !info.Mode().IsRegular() {
		return storageError(fmt.Errorf("%s is not a regular file; it is not removed", filepath.Base(path)))
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return storageError(fmt.Errorf("remove %s: %w", filepath.Base(path), err))
	}
	return nil
}
