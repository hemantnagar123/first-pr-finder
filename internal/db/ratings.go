package db

import (
	"context"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/rating"
	"github.com/jackc/pgx/v5"
)

type RepoName struct {
	ID       int64
	FullName string
}

// ReposToMeasure returns projects with open issues that were never measured,
// or not since the given time. Never measured ones come first.
func ReposToMeasure(ctx context.Context, db DB, since time.Time) ([]RepoName, error) {
	rows, err := db.Query(ctx, `
		SELECT id, full_name
		FROM repos
		WHERE (measured_at IS NULL OR measured_at < $1)
		  AND EXISTS (SELECT 1 FROM issues WHERE repo_id = repos.id AND state = 'OPEN')
		ORDER BY measured_at NULLS FIRST, id`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RepoName])
}

// SkipStats keeps the old numbers of a project that we could not measure, and
// saves when they count as measured, which decides when it gets its next turn.
func SkipStats(ctx context.Context, db DB, repoID int64, measuredAt time.Time) error {
	_, err := db.Exec(ctx, `UPDATE repos SET measured_at = $2 WHERE id = $1`, repoID, measuredAt)
	return err
}

func SaveStats(ctx context.Context, db DB, repoID int64, stats rating.Stats) error {
	_, err := db.Exec(ctx, `
		UPDATE repos
		SET outsider_prs = $2, outsider_merged = $3, reply_hours = $4, bot_first_prs = $5, measured_at = now()
		WHERE id = $1`,
		repoID, stats.OutsiderPRs, stats.Merged, stats.ReplyHours, stats.BotFirst)
	return err
}
