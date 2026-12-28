package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// LanguageReport says how far we are with a language, and how often we were
// wrong to call an issue free.
type LanguageReport struct {
	Language   string
	Projects   int // that match our rule or have open issues
	Checked    int // of those, how many had their turn at least once
	FreeNow    int
	Free       int // issues we ever called free
	TakenLater int // of those, how many are not free any more, closed ones left out
	Wrong      int // of those, how many were not free when we said so
}

func Report(ctx context.Context, db DB) ([]LanguageReport, error) {
	rows, err := db.Query(ctx, `
		WITH projects AS (
			SELECT language, count(*) AS total, count(visited_at) AS checked
			FROM repos
			WHERE found_at = (SELECT max(found_at) FROM repos)
			   OR EXISTS (SELECT 1 FROM issues WHERE repo_id = repos.id AND state = 'OPEN')
			GROUP BY language
		), answers AS (
			SELECT r.language,
			       count(*) FILTER (WHERE s.status = 'free') AS free_now,
			       count(f.issue_id)                         AS free,
			       count(*) FILTER (WHERE f.taken_later)     AS taken_later,
			       count(*) FILTER (WHERE f.wrong)           AS wrong
			FROM issues i
			JOIN repos r          ON r.id = i.repo_id
			JOIN issue_statuses s ON s.issue_id = i.id
			LEFT JOIN free_answers f ON f.issue_id = i.id
			GROUP BY r.language
		)
		SELECT language, p.total, p.checked,
		       COALESCE(free_now, 0), COALESCE(free, 0), COALESCE(taken_later, 0), COALESCE(wrong, 0)
		FROM projects p
		LEFT JOIN answers a USING (language)
		WHERE language IS NOT NULL
		ORDER BY p.total DESC, language`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[LanguageReport])
}
