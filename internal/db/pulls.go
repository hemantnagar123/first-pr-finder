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

// UnlinkedIssues returns the open issues of some projects that have no assignee
// and no pull request linked by GitHub, or only one without new code for 6
// months. The others count as taken already.
func UnlinkedIssues(ctx context.Context, db DB, repoIDs []int64) ([]UnlinkedIssue, error) {
	rows, err := db.Query(ctx, `
		SELECT i.id, r.full_name, i.number
		FROM issues i
		JOIN repos r ON r.id = i.repo_id
		WHERE i.state = 'OPEN' AND i.repo_id = ANY($1) AND NOT i.assigned
		  AND (NOT i.has_open_pr OR i.linked_pull_at <= now() - INTERVAL '6 months')
		ORDER BY i.id`, repoIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnlinkedIssue])
}

// Ref is how GitHub's search knows the issue.
func (i UnlinkedIssue) Ref() github.IssueRef {
	return github.IssueRef{Repo: i.Repo, Number: i.Number}
}

// SavePromisedPulls stores, for each issue, the dates of the open pull requests
// that promise to solve it.
func SavePromisedPulls(ctx context.Context, db DB, issues []UnlinkedIssue, pulls []github.PullDates) error {
	var ids []int64
	var lastCode, opened []*time.Time
	for i, issue := range issues {
		ids = append(ids, issue.ID)
		lastCode = append(lastCode, pulls[i].LastCode)
		opened = append(opened, pulls[i].Opened)
	}
	_, err := db.Exec(ctx, `
		UPDATE issues
		SET promised_pull_at = answer.last_code, promised_pull_opened = answer.opened
		FROM unnest($1::bigint[], $2::timestamptz[], $3::timestamptz[]) AS answer (id, last_code, opened)
		WHERE issues.id = answer.id
		  AND (issues.promised_pull_at, issues.promised_pull_opened) IS DISTINCT FROM (answer.last_code, answer.opened)`,
		ids, lastCode, opened)
	return err
}
