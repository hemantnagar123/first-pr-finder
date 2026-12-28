// Package db holds the code that talks to PostgreSQL.
package db

import (
	"context"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
)

// migrateLock is any number that nothing else in this database locks.
const migrateLock = 20261228

// Migrate runs every .sql file that this database has not run yet, in name
// order, and returns the names of the files it ran.
func Migrate(ctx context.Context, conn *pgx.Conn, files fs.FS) ([]string, error) {
	// The website and the collector may both start this at the same time, so
	// the second one waits here until the first is done.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateLock); err != nil {
		return nil, fmt.Errorf("wait for other migrations: %w", err)
	}
	defer conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, migrateLock)

	_, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			name   TEXT PRIMARY KEY,
			ran_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	if err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	names, err := fs.Glob(files, "*.sql") // sorted by name
	if err != nil {
		return nil, fmt.Errorf("list migration files: %w", err)
	}

	var ran []string
	for _, name := range names {
		var done bool
		err := conn.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name,
		).Scan(&done)
		if err != nil {
			return ran, fmt.Errorf("check %s: %w", name, err)
		}
		if done {
			continue
		}

		if err := runFile(ctx, conn, files, name); err != nil {
			return ran, fmt.Errorf("run %s: %w", name, err)
		}
		ran = append(ran, name)
	}
	return ran, nil
}

// runFile runs one file and records its name in a single transaction, so the
// database keeps both or neither.
func runFile(ctx context.Context, conn *pgx.Conn, files fs.FS, name string) error {
	sql, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after a successful Commit

	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
