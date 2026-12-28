package db

import (
	"context"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/jackc/pgx/v5"
)

type UnlinkedIssue struct {
	ID     int64
	Repo   string
	Number int
}

// UnlinkedIssues returns open issues that have no assignee and no pull request
// linked by GitHub, or only one without new code for 6 months. The others count
// as taken already.
func UnlinkedIssues(ctx context.Context, conn *pgx.Conn) ([]UnlinkedIssue, error) {
	rows, err := conn.Query(ctx, `
		SELECT i.id, r.full_name, i.number
		FROM issues i
		JOIN repos r ON r.id = i.repo_id
		WHERE i.state = 'OPEN' AND NOT i.assigned
		  AND (NOT i.has_open_pr OR i.linked_pull_at <= now() - INTERVAL '6 months')
		ORDER BY i.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnlinkedIssue])
}

// Ref is how GitHub's search knows the issue.
func (i UnlinkedIssue) Ref() github.IssueRef {
	return github.IssueRef{Repo: i.Repo, Number: i.Number}
}

// SavePromisedPulls stores, for each issue, when the open pull requests that
// promise to solve it last got new code, or nil if there are none.
func SavePromisedPulls(ctx context.Context, conn *pgx.Conn, issues []UnlinkedIssue, at []*time.Time) error {
	var ids []int64
	for _, issue := range issues {
		ids = append(ids, issue.ID)
	}
	_, err := conn.Exec(ctx, `
		UPDATE issues
		SET promised_pull_at = answer.at
		FROM unnest($1::bigint[], $2::timestamptz[]) AS answer (id, at)
		WHERE issues.id = answer.id AND issues.promised_pull_at IS DISTINCT FROM answer.at`,
		ids, at)
	return err
}
