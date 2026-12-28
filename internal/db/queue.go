package db

import (
	"context"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/jackc/pgx/v5"
)

// LastSearch says when we last searched GitHub for projects. It returns nil if
// we never did.
func LastSearch(ctx context.Context, db DB) (*time.Time, error) {
	var at *time.Time
	err := db.QueryRow(ctx, `SELECT max(found_at) FROM repos`).Scan(&at)
	return at, err
}

// SaveFound adds the projects that a search returned, and updates the ones we
// already have.
func SaveFound(ctx context.Context, db DB, repos []github.Repo, foundAt time.Time) error {
	var ids, names []string
	var languages []*string // nil when GitHub has not detected one
	var stars []int
	var pushes []*time.Time
	seen := map[string]bool{}
	for _, repo := range repos {
		if seen[repo.ID] {
			continue
		}
		seen[repo.ID] = true
		var language *string
		if repo.PrimaryLanguage != nil {
			language = &repo.PrimaryLanguage.Name
		}
		ids = append(ids, repo.ID)
		names = append(names, repo.NameWithOwner)
		languages = append(languages, language)
		stars = append(stars, repo.StargazerCount)
		pushes = append(pushes, repo.PushedAt)
	}
	_, err := db.Exec(ctx, `
		INSERT INTO repos (github_id, full_name, language, stars, last_push, checked_at, found_at)
		SELECT *, $6::timestamptz, $6::timestamptz
		FROM unnest($1::text[], $2::text[], $3::text[], $4::int[], $5::timestamptz[])
		ON CONFLICT (github_id) DO UPDATE SET
			full_name  = EXCLUDED.full_name,
			language   = EXCLUDED.language,
			stars      = EXCLUDED.stars,
			last_push  = EXCLUDED.last_push,
			checked_at = EXCLUDED.checked_at,
			found_at   = EXCLUDED.found_at`,
		ids, names, languages, stars, pushes, foundAt)
	return err
}

type QueuedRepo struct {
	ID       int64
	GitHubID string
	FullName string
}

// NextRepos returns the projects whose turn it is in a run that began at
// started. Half of them are new, so that new ones get in while the old ones stay
// up to date. If one half runs out, the other fills its place.
//
// It leaves out projects without a language, because visitors choose by
// language, and projects that the last search did not find and that have no open
// issues.
func NextRepos(ctx context.Context, db DB, started time.Time, limit int) ([]QueuedRepo, error) {
	rows, err := db.Query(ctx, `
		SELECT id, github_id, full_name
		FROM (
			-- The hash mixes new projects, so all languages and sizes grow together.
			SELECT id, github_id, full_name,
			       row_number() OVER (
			           PARTITION BY visited_at IS NULL
			           ORDER BY visited_at, md5(github_id)
			       ) AS place
			FROM repos
			WHERE language IS NOT NULL
			  AND (visited_at IS NULL OR visited_at < $1)
			  AND (found_at = (SELECT max(found_at) FROM repos)
			       OR EXISTS (SELECT 1 FROM issues WHERE repo_id = repos.id AND state = 'OPEN'))
		) AS queue
		ORDER BY place, id
		LIMIT $2`, started, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[QueuedRepo])
}

// EndTurn sends projects to the back of the queue. Looked is when we began to
// read their issues.
func EndTurn(ctx context.Context, db DB, repoIDs []int64, looked time.Time) error {
	_, err := db.Exec(ctx,
		`UPDATE repos SET visited_at = $2, answered_at = $2 WHERE id = ANY($1)`, repoIDs, looked)
	return err
}

// SkipTurn sends a project to the back of the queue after an error, so that it
// does not hold up the others.
func SkipTurn(ctx context.Context, db DB, repoID int64, at time.Time) error {
	_, err := db.Exec(ctx, `UPDATE repos SET visited_at = $2 WHERE id = $1`, repoID, at)
	return err
}
