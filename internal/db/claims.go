package db

import (
	"context"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/claim"
	"github.com/jackc/pgx/v5"
)

type UnreadIssue struct {
	GitHubID  string
	UpdatedAt time.Time
}

// UnreadIssues returns the open issues of some projects that changed since we
// last read their comments, whose comments we never read, or that another reader
// read.
func UnreadIssues(ctx context.Context, db DB, repoIDs []int64, reader string) ([]UnreadIssue, error) {
	rows, err := db.Query(ctx, `
		SELECT github_id, updated_at
		FROM issues
		WHERE state = 'OPEN' AND repo_id = ANY($2)
		  AND (comments_upto IS DISTINCT FROM updated_at OR comments_reader IS DISTINCT FROM $1)
		ORDER BY id`, reader, repoIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnreadIssue])
}

// SaveClaims stores what the comments of some issues said, in one trip because
// the live database is far away. It records the updated_at from before we read
// them, so a comment that arrives meanwhile is read next time.
func SaveClaims(ctx context.Context, db DB, issues []UnreadIssue, claims []claim.Claims, reader string) error {
	var ids []string
	var updated []time.Time
	var given, unclear, asked []*time.Time
	for i, issue := range issues {
		ids = append(ids, issue.GitHubID)
		updated = append(updated, issue.UpdatedAt)
		given = append(given, claims[i].GivenAt)
		unclear = append(unclear, claims[i].UnclearAt)
		asked = append(asked, claims[i].AskedAt)
	}
	_, err := db.Exec(ctx, `
		UPDATE issues
		SET given_at = read.given_at, unclear_at = read.unclear_at, asked_at = read.asked_at,
		    comments_upto = read.updated_at, comments_reader = $6
		FROM unnest($1::text[], $2::timestamptz[], $3::timestamptz[], $4::timestamptz[], $5::timestamptz[])
		     AS read (github_id, updated_at, given_at, unclear_at, asked_at)
		WHERE issues.github_id = read.github_id`,
		ids, updated, given, unclear, asked, reader)
	return err
}
