package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrationsFS exposes the embedded migrations (used by sqlc and tests).
func MigrationsFS() (fs.FS, error) {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, fmt.Errorf("sub migrations fs: %w", err)
	}
	return sub, nil
}

const (
	dieselTable = "__diesel_schema_migrations"
	gooseTable  = "goose_db_version"
)

// Migrate applies every pending migration. A database previously managed by the Rust
// (Diesel) version is adopted: its applied versions are recorded in goose's table first.
func Migrate(ctx context.Context, handle *sql.DB) error {
	if err := adoptDieselHistory(ctx, handle); err != nil {
		return err
	}
	return runMigrations(ctx, handle, func(ctx context.Context, provider *goose.Provider) error {
		if _, err := provider.Up(ctx); err != nil {
			return fmt.Errorf("apply migrations: %w", err)
		}
		return nil
	})
}

// DownTo reverts every migration above version. It runs with the same foreign key handling as Migrate, so a rebuild that
// drops a parent table reverts without deleting its children. It is for tests and manual recovery.
func DownTo(ctx context.Context, handle *sql.DB, version int64) error {
	return runMigrations(ctx, handle, func(ctx context.Context, provider *goose.Provider) error {
		if _, err := provider.DownTo(ctx, version); err != nil {
			return fmt.Errorf("revert migrations: %w", err)
		}
		return nil
	})
}

// runMigrations runs fn with foreign keys suspended, then checks that no reference is broken.
func runMigrations(ctx context.Context, handle *sql.DB, fn func(context.Context, *goose.Provider) error) error {
	files, err := MigrationsFS()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	restore, err := suspendForeignKeys(ctx, handle)
	if err != nil {
		return err
	}
	runErr := fn(ctx, provider)
	return errors.Join(runErr, restore())
}

// suspendForeignKeys turns enforcement off for a run of migrations. SQLite ignores the pragma inside a transaction, and a
// migration that rebuilds a parent table drops it: with the keys on, the drop deletes every child row (CASCADE) or is refused
// (RESTRICT). The pool is held to one connection for the run, so the pragma reaches every statement of it. The returned
// function turns the keys back on, checks for broken references and restores the pool size.
func suspendForeignKeys(ctx context.Context, handle *sql.DB) (func() error, error) {
	previous := handle.Stats().MaxOpenConnections
	handle.SetMaxOpenConns(1)
	if _, err := handle.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		handle.SetMaxOpenConns(previous)
		return nil, fmt.Errorf("turn foreign keys off for the migrations: %w", err)
	}
	return func() error {
		defer handle.SetMaxOpenConns(previous)
		if _, err := handle.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
			return fmt.Errorf("turn foreign keys on after the migrations: %w", err)
		}
		return checkForeignKeys(ctx, handle)
	}, nil
}

// checkForeignKeys fails when a reference points at no row, naming the table where the first one is.
func checkForeignKeys(ctx context.Context, handle *sql.DB) error {
	rows, err := handle.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("check foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		var table string
		var rowID sql.NullInt64
		var parent string
		var keyID int
		if err := rows.Scan(&table, &rowID, &parent, &keyID); err != nil {
			return fmt.Errorf("check foreign keys: %w", err)
		}
		return fmt.Errorf("foreign key check: the migrations left a reference to %s with no row in %s", table, parent)
	}
	return rows.Err()
}

// adoptDieselHistory copies Diesel's applied versions into goose's version table when the
// database was created by the Rust version and normalizes version numbers to goose's 14-digit format.
// It also cleans up any legacy 18-digit versions and drops the Diesel table so no Diesel traces remain.
func adoptDieselHistory(ctx context.Context, handle *sql.DB) error {
	hasDiesel, err := tableExists(ctx, handle, dieselTable)
	if err != nil {
		return err
	}
	hasGoose, err := tableExists(ctx, handle, gooseTable)
	if err != nil {
		return err
	}
	if !hasDiesel && !hasGoose {
		return nil
	}

	tx, err := handle.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin adoption: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if !hasGoose {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE `+gooseTable+` (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT (datetime('now')))`); err != nil {
			return fmt.Errorf("create goose table: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+gooseTable+` (version_id, is_applied) VALUES (0, 1)`); err != nil {
			return fmt.Errorf("seed goose table: %w", err)
		}
	}

	if hasDiesel {
		// Diesel recorded versions with 18 digits (e.g. YYYYMMDDHHMMSS0000) or hyphens.
		// Normalize to Goose's 14-digit (YYYYMMDDHHMMSS) integer format.
		if _, err := tx.ExecContext(ctx, `INSERT INTO `+gooseTable+` (version_id, is_applied)
		SELECT DISTINCT CAST(SUBSTR(REPLACE(d.version, '-', ''), 1, 14) AS INTEGER), 1
		FROM `+dieselTable+` d
		WHERE CAST(SUBSTR(REPLACE(d.version, '-', ''), 1, 14) AS INTEGER) > 0
		  AND NOT EXISTS (
		      SELECT 1 FROM `+gooseTable+` g
		      WHERE g.version_id = CAST(SUBSTR(REPLACE(d.version, '-', ''), 1, 14) AS INTEGER)
		  )
		ORDER BY d.version`); err != nil {
			return fmt.Errorf("adopt diesel versions: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS `+dieselTable); err != nil {
			return fmt.Errorf("drop diesel table: %w", err)
		}
	}

	// Fix any previously-adopted 18-digit versions in gooseTable (e.g. from an earlier migration attempt).
	if _, err := tx.ExecContext(ctx, `UPDATE `+gooseTable+`
		SET version_id = CAST(SUBSTR(CAST(version_id AS TEXT), 1, 14) AS INTEGER)
		WHERE version_id > 100000000000000`); err != nil {
		return fmt.Errorf("normalize legacy goose version ids: %w", err)
	}

	// Remove any duplicate version_id rows if present.
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+gooseTable+`
		WHERE id NOT IN (
		    SELECT MIN(id) FROM `+gooseTable+` GROUP BY version_id
		)`); err != nil {
		return fmt.Errorf("deduplicate goose version ids: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit adoption: %w", err)
	}
	return nil
}

func tableExists(ctx context.Context, handle *sql.DB, name string) (bool, error) {
	var count int
	err := handle.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check table %s: %w", name, err)
	}
	return count > 0, nil
}
