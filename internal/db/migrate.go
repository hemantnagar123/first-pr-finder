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
//
// The website and the collector may both start this at the same time, so every
// change takes a lock first. The lock belongs to a transaction and not to the
// connection, because Neon's pooler may switch connections between transactions.
func Migrate(ctx context.Context, conn *pgx.Conn, files fs.FS) ([]string, error) {
	err := locked(ctx, conn, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS schema_migrations (
				name   TEXT PRIMARY KEY,
				ran_at TIMESTAMPTZ NOT NULL DEFAULT now()
			)`)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	names, err := fs.Glob(files, "*.sql") // sorted by name
	if err != nil {
		return nil, fmt.Errorf("list migration files: %w", err)
	}

	var ran []string
	for _, name := range names {
		didRun, err := runFile(ctx, conn, files, name)
		if err != nil {
			return ran, fmt.Errorf("run %s: %w", name, err)
		}
		if didRun {
			ran = append(ran, name)
		}
	}
	return ran, nil
}

// runFile runs one file, unless this database already ran it. It records the
// file's name in the same transaction, so the database keeps both or neither.
func runFile(ctx context.Context, conn *pgx.Conn, files fs.FS, name string) (ran bool, err error) {
	sql, err := fs.ReadFile(files, name)
	if err != nil {
		return false, err
	}
	err = locked(ctx, conn, func(tx pgx.Tx) error {
		// Look only now that we have the lock: another program may have run it
		// while we waited.
		var done bool
		err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name,
		).Scan(&done)
		if err != nil || done {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		ran = true
		_, err = tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name)
		return err
	})
	return ran && err == nil, err
}

// locked calls change in a transaction that only one program at a time can be
// in. Postgres releases the lock when the transaction ends, even after a crash.
func locked(ctx context.Context, conn *pgx.Conn, change func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrateLock); err != nil {
			return fmt.Errorf("wait for other migrations: %w", err)
		}
		return change(tx)
	})
}
