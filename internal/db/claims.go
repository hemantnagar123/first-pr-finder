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

// UnreadIssues returns open issues that changed since we last read their
// comments, or whose comments we never read.
func UnreadIssues(ctx context.Context, conn *pgx.Conn) ([]UnreadIssue, error) {
	rows, err := conn.Query(ctx, `
		SELECT github_id, updated_at
		FROM issues
		WHERE state = 'OPEN' AND comments_upto IS DISTINCT FROM updated_at
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnreadIssue])
}

// SaveClaims stores what the comments said. It records the updated_at from
// before we read them, so a comment that arrives meanwhile is read next time.
func SaveClaims(ctx context.Context, conn *pgx.Conn, issue UnreadIssue, claims claim.Claims) error {
	_, err := conn.Exec(ctx, `
		UPDATE issues
		SET given_at = $2, unclear_at = $3, asked_at = $4, comments_upto = $5
		WHERE github_id = $1`,
		issue.GitHubID, claims.GivenAt, claims.UnclearAt, claims.AskedAt, issue.UpdatedAt)
	return err
}
