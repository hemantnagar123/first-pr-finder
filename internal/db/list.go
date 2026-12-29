package db

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Languages are the ones that visitors can choose, in the order of the page.
// Before a new one goes in, check by hand how often its "free" is right.
var Languages = []string{"Go", "Python", "TypeScript", "JavaScript", "Rust", "Java", "C++"}

// Filter says which issues to list. Empty fields mean no filter.
type Filter struct {
	Search     string   // every word must be in the title, project name or a label
	Languages  []string // projects in any of these
	MinStars   int
	MaxStars   int
	MaxAgeDays int    // days since the issue was opened
	Event      string // only projects that took part in it, GSoC or LFX
	Good       bool   // only projects rated good to newcomers
	Unclaimed  bool   // only issues that nobody asked for or works on
	Taken      bool   // also list taken issues, at the end
	Page       int    // starts at 1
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
	ReplyHours    *float64 // nil if the team did not answer most pull requests
	MergedPercent *int     // nil if there were none to look at
	BotFirst      bool     // most pull requests got a bot's reply before the team's answer

	GSoCYears []int // when its organisation took part, oldest first
	LFXYears  []int // when the project itself took part

	CanAsk bool // we have its docs, so visitors can ask about them

	Total int // how many issues match, over all pages
}

const (
	PageSize = 20

	// perProject is how many issues a project may show before every other
	// project has had its turn. After that comes the next round.
	perProject = 2
)

// ListIssues returns one page of open issues. Free ones come first. Within a round, good projects come before the others, and
// the ones that reply fastest come before slower ones.
func ListIssues(ctx context.Context, pool *pgxpool.Pool, filter Filter) ([]ListedIssue, error) {
	words := strings.Fields(strings.ToLower(filter.Search))
	languages := make([]string, len(filter.Languages)) // never nil, which would be NULL
	for i, language := range filter.Languages {
		languages[i] = strings.ToLower(language)
	}
	rows, err := pool.Query(ctx, `
		WITH listed AS (
			SELECT i.*, s.status, s.reason,
			       r.full_name, r.language, r.stars, r.reply_hours, g.rating,
			       r.outsider_merged * 100 / NULLIF(r.outsider_prs, 0) AS merged_percent,
			       COALESCE(r.bot_first_prs * 2 > r.outsider_prs, false) AS bot_first,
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
			  AND (cardinality($2::text[]) = 0 OR lower(r.language) = ANY($2))
			  AND (NOT $7 OR g.rating = 'good to newcomers')
			  AND r.stars >= $8
			  AND ($9 = 0 OR r.stars <= $9)
			  AND ($10 = 0 OR i.created_at > now() - make_interval(days => $10))
			  AND (NOT $11 OR (NOT i.assigned AND NOT i.has_open_pr AND i.promised_pull_at IS NULL
			                   AND i.merged_pull_at IS NULL
			                   AND COALESCE(i.given_at, i.unclear_at, i.asked_at) IS NULL))
			  AND ($12 = '' OR EXISTS (
			      SELECT 1 FROM event_members e
			      WHERE e.event = $12 AND e.name IN (lower(r.full_name), lower(split_part(r.full_name, '/', 1)))))
			  AND NOT EXISTS (
			      SELECT 1 FROM unnest($3::text[]) AS word
			      WHERE strpos(lower(i.title || ' ' || r.full_name), word) = 0
			        AND NOT EXISTS (SELECT 1 FROM issue_labels l
			                        WHERE l.issue_id = i.id AND strpos(l.name, word) > 0))
		)
		SELECT title, url, number,
		       ARRAY(SELECT name FROM issue_labels WHERE issue_id = listed.id ORDER BY name),
		       status, reason, created_at, checked_at,
		       full_name, language, stars, rating, reply_hours, merged_percent, bot_first,
		       ARRAY(SELECT DISTINCT year FROM event_members
		             WHERE event = 'gsoc' AND name IN (lower(full_name), lower(split_part(full_name, '/', 1))) ORDER BY year),
		       ARRAY(SELECT year FROM event_members WHERE event = 'lfx' AND name = lower(full_name) ORDER BY year),
		       EXISTS (SELECT 1 FROM doc_sections d WHERE d.repo_id = listed.repo_id),
		       count(*) OVER ()
		FROM listed
		ORDER BY array_position(ARRAY['free', 'maybe taken', 'taken'], status),
		         (nth - 1) / $4::int,
		         array_position(ARRAY['good to newcomers', 'not enough data', 'merges few', 'slow to reply'], rating),
		         reply_hours NULLS LAST,
		         repo_id, nth
		LIMIT $5 OFFSET $6`,
		filter.Taken, languages, words,
		perProject, PageSize, (filter.Page-1)*PageSize,
		filter.Good, filter.MinStars, filter.MaxStars, filter.MaxAgeDays, filter.Unclaimed, filter.Event)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ListedIssue])
}
