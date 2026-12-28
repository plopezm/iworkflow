// Package db opens the SQLite database and applies the embedded migrations.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// databaseMode is the mode of the database file and of its write-ahead and shared-memory files. The database holds the secrets
// of the integrations, so only its owner may read or write it. Windows has no such mode bits, so it is not applied there.
const databaseMode os.FileMode = 0o600

// connectionPragmas are applied to every new SQLite connection.
var connectionPragmas = []string{
	"foreign_keys(1)",
	"journal_mode(WAL)",
	"busy_timeout(5000)",
	"synchronous(NORMAL)",
	"temp_store(MEMORY)",
}

// Open opens (creating the parent folder if needed) the SQLite database at path. The database file, and the write-ahead and
// shared-memory files beside it, are owner-only. The folder keeps its mode.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create database folder: %w", err)
		}
	}
	if err := restrictFiles(path, true); err != nil {
		return nil, err
	}
	handle, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := handle.PingContext(ctx); err != nil {
		_ = handle.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	// The first connection creates the write-ahead and shared-memory files, so they are restricted once it has run.
	if err := restrictFiles(path, false); err != nil {
		_ = handle.Close()
		return nil, err
	}
	return handle, nil
}

// restrictFiles sets the owner-only mode on the database file and on its side files that exist. With create, it also creates
// the database file first, so the mode is set before SQLite opens it. In-memory databases have no file and are left alone.
func restrictFiles(path string, create bool) error {
	if runtime.GOOS == "windows" || path == "" || path == ":memory:" || path == "file::memory:" {
		return nil
	}
	if create {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, databaseMode)
			if err != nil {
				return fmt.Errorf("create database file: %w", err)
			}
			if err := file.Close(); err != nil {
				return fmt.Errorf("create database file: %w", err)
			}
		}
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := chmodIfPresent(name); err != nil {
			return err
		}
	}
	return nil
}

// chmodIfPresent sets databaseMode on name when it exists and has another mode.
func chmodIfPresent(name string) error {
	return restrictIfPresent(name, os.Chmod)
}

// restrictIfPresent is chmodIfPresent with the chmod injected, so the race with SQLite removing a side file can be tested.
func restrictIfPresent(name string, chmod func(string, fs.FileMode) error) error {
	info, err := os.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the mode of %s: %w", filepath.Base(name), err)
	}
	if info.Mode().Perm() == databaseMode {
		return nil
	}
	if err := chmod(name, databaseMode); err != nil {
		// SQLite removes its side files: one that is gone since the stat needs no restriction.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("restrict %s: %w", filepath.Base(name), err)
	}
	return nil
}

func dsn(path string) string {
	query := url.Values{}
	for _, pragma := range connectionPragmas {
		query.Add("_pragma", pragma)
	}
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + query.Encode()
}
