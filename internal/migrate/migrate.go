// Package migrate applies the SQL files embedded in db/migrations against a
// live connection, tracking what's already been applied in a
// schema_migrations table.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"

	dbassets "github.com/CyanStudiosDesign/Go-Backend/db"
)

// advisoryLockID is an arbitrary constant used to serialize migrations when
// cmd/setup and cmd/server might run them concurrently.
const advisoryLockID = 851972025

// Apply runs any pending migrations from db/migrations, in filename order,
// each inside its own transaction. Safe to call repeatedly.
func Apply(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquiring connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", advisoryLockID); err != nil {
		return fmt.Errorf("acquiring migration lock: %w", err)
	}
	defer conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", advisoryLockID)

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version     TEXT PRIMARY KEY,
			applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("bootstrapping schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(dbassets.MigrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("reading embedded migrations: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		version := entry.Name()

		var applied bool
		if err := conn.QueryRowContext(ctx,
			"SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)", version,
		).Scan(&applied); err != nil {
			return fmt.Errorf("checking migration %s: %w", version, err)
		}

		if applied {
			continue
		}

		contents, err := fs.ReadFile(dbassets.MigrationsFS, "migrations/"+version)
		if err != nil {
			return fmt.Errorf("reading migration %s: %w", version, err)
		}

		if err := applyOne(ctx, conn, version, string(contents)); err != nil {
			return err
		}
	}

	return nil
}

func applyOne(ctx context.Context, conn *sql.Conn, version, sqlText string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction for migration %s: %w", version, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, sqlText); err != nil {
		return fmt.Errorf("applying migration %s: %w", version, err)
	}

	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
		return fmt.Errorf("recording migration %s: %w", version, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing migration %s: %w", version, err)
	}

	return nil
}

// Seed applies db/seed/seed.sql once. Not tracked in schema_migrations —
// only run when explicitly requested (cmd/setup --seed).
func Seed(ctx context.Context, db *sql.DB) error {
	contents, err := fs.ReadFile(dbassets.SeedFS, "seed/seed.sql")
	if err != nil {
		return fmt.Errorf("reading embedded seed: %w", err)
	}

	if _, err := db.ExecContext(ctx, string(contents)); err != nil {
		return fmt.Errorf("applying seed: %w", err)
	}

	return nil
}
