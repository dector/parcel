package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

//go:embed migrations/001_catalog.sql
var catalogMigration string

//go:embed migrations/002_upload_tokens.sql
var uploadTokensMigration string

//go:embed migrations/003_upload_token_ids.sql
var uploadTokenIDsMigration string

//go:embed migrations/004_auth.sql
var authMigration string

//go:embed migrations/005_upload_token_created_at.sql
var uploadTokenCreatedAtMigration string

//go:embed migrations/006_upload_token_last_used_at.sql
var uploadTokenLastUsedAtMigration string

//go:embed migrations/007_upload_lost.sql
var uploadLostMigration string

//go:embed migrations/008_build_git_metadata.sql
var buildGitMetadataMigration string

// Open creates the database if needed and applies its schema migrations.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	// Let concurrent writes wait briefly for SQLite's writer lock.
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return db, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, catalogMigration); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, uploadTokensMigration); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.ExecContext(ctx, uploadTokenIDsMigration); err != nil {
			return err
		}
		fallthrough
	case 3:
		if _, err := tx.ExecContext(ctx, authMigration); err != nil {
			return err
		}
		fallthrough
	case 4:
		if _, err := tx.ExecContext(ctx, uploadTokenCreatedAtMigration); err != nil {
			return err
		}
		fallthrough
	case 5:
		if _, err := tx.ExecContext(ctx, uploadTokenLastUsedAtMigration); err != nil {
			return err
		}
		fallthrough
	case 6:
		if _, err := tx.ExecContext(ctx, uploadLostMigration); err != nil {
			return err
		}
		fallthrough
	case 7:
		if _, err := tx.ExecContext(ctx, buildGitMetadataMigration); err != nil {
			return err
		}
		fallthrough
	case 8:
		// The database is already up to date.
	default:
		return fmt.Errorf("unsupported schema version %d", version)
	}
	return tx.Commit()
}
