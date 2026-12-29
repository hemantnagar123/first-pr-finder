package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// The events we know, as the table event_members names them.
const (
	GSoC = "gsoc"
	LFX  = "lfx"
)

// SaveEvent replaces who took part in an event in one year, all or nothing.
func SaveEvent(ctx context.Context, db DB, event string, year int, names []string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after a successful Commit

	if _, err := tx.Exec(ctx, `DELETE FROM event_members WHERE event = $1 AND year = $2`, event, year); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO event_members (event, year, name)
		SELECT $1, $2, unnest($3::text[])`, event, year, names); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EventYears returns the years of an event that we have saved.
func EventYears(ctx context.Context, db DB, event string) ([]int, error) {
	rows, err := db.Query(ctx, `SELECT DISTINCT year FROM event_members WHERE event = $1`, event)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}
