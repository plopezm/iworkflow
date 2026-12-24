package persistence

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

// memoryMigrationFiles are the migrations of a bot's file. They are separate from the main database's migrations, and
// the version table goose keeps lives in the bot's file too.
//
//go:embed memory_migrations/*.sql
var memoryMigrationFiles embed.FS

// MigrateMemorySchema brings a bot's file to the latest schema.
func MigrateMemorySchema(ctx context.Context, handle *sql.DB) error {
	provider, err := memoryProvider(handle)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply memory migrations: %w", err)
	}
	return nil
}

// RollbackMemorySchema reverts every migration of a bot's file, dropping its tables.
func RollbackMemorySchema(ctx context.Context, handle *sql.DB) error {
	provider, err := memoryProvider(handle)
	if err != nil {
		return err
	}
	if _, err := provider.DownTo(ctx, 0); err != nil {
		return fmt.Errorf("revert memory migrations: %w", err)
	}
	return nil
}

func memoryProvider(handle *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(memoryMigrationFiles, "memory_migrations")
	if err != nil {
		return nil, fmt.Errorf("sub memory migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	if err != nil {
		return nil, fmt.Errorf("create memory migration provider: %w", err)
	}
	return provider, nil
}
