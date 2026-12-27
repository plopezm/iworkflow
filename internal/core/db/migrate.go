package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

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
	migrator, err := NewMigrator(handle)
	if err != nil {
		return err
	}
	if _, err := migrator.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// Migrator steps through the migrations of one database. Every run has the foreign key handling of Migrate, which a migration
// that rebuilds a parent table needs (see suspendForeignKeys). Code that steps the schema, such as the tests of the upgrades,
// goes through it rather than through goose directly.
type Migrator struct {
	handle   *sql.DB
	provider *goose.Provider
}

// NewMigrator returns the migrator of a database, over the embedded migrations.
func NewMigrator(handle *sql.DB) (*Migrator, error) {
	files, err := MigrationsFS()
	if err != nil {
		return nil, err
	}
	return NewMigratorFS(handle, files)
}

// NewMigratorFS returns the migrator of a database over the given migrations. Tests use it to run a changed migration.
func NewMigratorFS(handle *sql.DB, files fs.FS) (*Migrator, error) {
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	if err != nil {
		return nil, fmt.Errorf("create migration provider: %w", err)
	}
	return &Migrator{handle: handle, provider: provider}, nil
}

// Up applies every pending migration.
func (m *Migrator) Up(ctx context.Context) ([]*goose.MigrationResult, error) {
	return suspended(ctx, m.handle, func() ([]*goose.MigrationResult, error) { return m.provider.Up(ctx) })
}

// UpTo applies the pending migrations up to version.
func (m *Migrator) UpTo(ctx context.Context, version int64) ([]*goose.MigrationResult, error) {
	return suspended(ctx, m.handle, func() ([]*goose.MigrationResult, error) { return m.provider.UpTo(ctx, version) })
}

// Down reverts the last applied migration.
func (m *Migrator) Down(ctx context.Context) (*goose.MigrationResult, error) {
	return suspended(ctx, m.handle, func() (*goose.MigrationResult, error) { return m.provider.Down(ctx) })
}

// DownTo reverts every migration above version.
func (m *Migrator) DownTo(ctx context.Context, version int64) ([]*goose.MigrationResult, error) {
	return suspended(ctx, m.handle, func() ([]*goose.MigrationResult, error) { return m.provider.DownTo(ctx, version) })
}

// suspended runs one step with foreign keys suspended, then checks the database and restores the keys.
func suspended[T any](ctx context.Context, handle *sql.DB, step func() (T, error)) (T, error) {
	var zero T
	restore, err := suspendForeignKeys(ctx, handle)
	if err != nil {
		return zero, err
	}
	result, stepErr := step()
	return result, errors.Join(stepErr, restore())
}

// suspendForeignKeys turns enforcement off for a run of migrations. SQLite ignores the pragma inside a transaction, and a
// migration that rebuilds a parent table drops it: with the keys on, the drop deletes every child row (CASCADE) or is refused
// (RESTRICT). The pool is held to one connection for the run, so the pragma reaches every statement of it. The returned
// function turns the keys back on. A broken reference is only logged: the rebuilds guard their own references inside their
// transaction (see the codex provider migration), so a run never commits a break, and a reference that was already broken must
// not stop the start. It restores the pool size either way.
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
		broken, err := foreignKeyViolations(ctx, handle)
		if err != nil {
			return err
		}
		if len(broken) > 0 {
			slog.Warn("database has references to rows that do not exist", "table", broken[0].table, "parent", broken[0].parent, "count", len(broken))
		}
		return nil
	}, nil
}

// violation is one reference that points at no row: the table that holds it and the table it should point at.
type violation struct {
	table  string
	parent string
}

// foreignKeyViolations lists the references that point at no row.
func foreignKeyViolations(ctx context.Context, handle *sql.DB) ([]violation, error) {
	rows, err := handle.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return nil, fmt.Errorf("check foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []violation
	for rows.Next() {
		var v violation
		var rowID sql.NullInt64
		var keyID int
		if err := rows.Scan(&v.table, &rowID, &v.parent, &keyID); err != nil {
			return nil, fmt.Errorf("check foreign keys: %w", err)
		}
		found = append(found, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("check foreign keys: %w", err)
	}
	return found, nil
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
