package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Filter says which issues to list. Empty fields mean no filter.
type Filter struct {
	Search   string // part of the title, project name or a label
	Language string
	Taken    bool // also list taken issues, at the end
	Page     int  // starts at 1
}

type ListedIssue struct {
	Title     string
	URL       string
	Number    int
	Labels    []string
	Status    string
	Reason    string
	CreatedAt time.Time
	CheckedAt time.Time

	Project       string
	Language      *string // nil if GitHub has not detected one
	Stars         int
	Rating        string
	ReplyHours    *float64 // nil if most pull requests got no reply
	MergedPercent *int     // nil if there were none to look at
}

const (
	pageSize = 20

	// perProject is how many issues a project may show before every other
	// project has had its turn. After that comes the next round.
	perProject = 2
)

// ListIssues returns one page of open issues and whether there are more. Free
// ones come first. Within a round, good projects come before the others, and
// the ones that reply fastest come before slower ones.
func ListIssues(ctx context.Context, pool *pgxpool.Pool, filter Filter) ([]ListedIssue, bool, error) {
	rows, err := pool.Query(ctx, `
		WITH listed AS (
			SELECT i.*, s.status, s.reason,
			       r.full_name, r.language, r.stars, r.reply_hours, g.rating,
			       r.outsider_merged * 100 / NULLIF(r.outsider_prs, 0) AS merged_percent,
			       row_number() OVER (
			           PARTITION BY i.repo_id, s.status
			           ORDER BY i.created_at DESC, i.id
			       ) AS nth
			FROM issues i
			JOIN issue_statuses s ON s.issue_id = i.id
			JOIN repos r          ON r.id = i.repo_id
			JOIN repo_ratings g   ON g.repo_id = i.repo_id
			WHERE i.state = 'OPEN'
			  AND (s.status IN ('free', 'maybe taken') OR ($1 AND s.status = 'taken'))
			  AND ($2 = '' OR lower(r.language) = lower($2))
			  AND ($3 = '' OR strpos(lower(i.title), lower($3)) > 0
			               OR strpos(lower(r.full_name), lower($3)) > 0
			               OR EXISTS (SELECT 1 FROM issue_labels l
			                          WHERE l.issue_id = i.id AND strpos(l.name, lower($3)) > 0))
		)
		SELECT title, url, number,
		       ARRAY(SELECT name FROM issue_labels WHERE issue_id = listed.id ORDER BY name),
		       status, reason, created_at, checked_at,
		       full_name, language, stars, rating, reply_hours, merged_percent
		FROM listed
		ORDER BY array_position(ARRAY['free', 'maybe taken', 'taken'], status),
		         (nth - 1) / $4::int,
		         array_position(ARRAY['good to newcomers', 'not enough data', 'merges few', 'slow to reply'], rating),
		         reply_hours NULLS LAST,
		         repo_id, nth
		LIMIT $5 OFFSET $6`,
		filter.Taken, filter.Language, filter.Search,
		perProject, pageSize+1, (filter.Page-1)*pageSize)
	if err != nil {
		return nil, false, err
	}
	issues, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ListedIssue])
	if err != nil {
		return nil, false, err
	}
	// We asked for one issue too many, only to see whether there is a next page.
	if len(issues) > pageSize {
		return issues[:pageSize], true, nil
	}
	return issues, false, nil
}
