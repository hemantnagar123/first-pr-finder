package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/jackc/pgx/v5"
)

// SaveIssues adds new issues and their projects, and overwrites the ones we
// already have. All of them are saved, or none.
func SaveIssues(ctx context.Context, conn *pgx.Conn, issues []github.Issue, checkedAt time.Time) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after a successful Commit

	repoIDs := map[string]int64{} // GitHub's project ID -> our repos.id
	for _, issue := range issues {
		repo := issue.Repository
		repoID, saved := repoIDs[repo.ID]
		if !saved {
			repoID, err = saveRepo(ctx, tx, repo, checkedAt)
			if err != nil {
				return fmt.Errorf("save project %s: %w", repo.NameWithOwner, err)
			}
			repoIDs[repo.ID] = repoID
		}

		var issueID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO issues (github_id, repo_id, number, title, url, state, created_at, updated_at, checked_at, assigned, has_open_pr)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (github_id) DO UPDATE SET
				repo_id     = EXCLUDED.repo_id,
				number      = EXCLUDED.number,
				title       = EXCLUDED.title,
				url         = EXCLUDED.url,
				state       = EXCLUDED.state,
				updated_at  = EXCLUDED.updated_at,
				checked_at  = EXCLUDED.checked_at,
				assigned    = EXCLUDED.assigned,
				has_open_pr = EXCLUDED.has_open_pr
			RETURNING id`,
			issue.ID, repoID, issue.Number, issue.Title, issue.URL, issue.State,
			issue.CreatedAt, issue.UpdatedAt, checkedAt,
			issue.Assignees.TotalCount > 0, issue.HasOpenPR(),
		).Scan(&issueID)
		if err != nil {
			return fmt.Errorf("save issue %s: %w", issue.URL, err)
		}
		if err := saveLabels(ctx, tx, issueID, issue); err != nil {
			return fmt.Errorf("save labels of %s: %w", issue.URL, err)
		}
	}
	return tx.Commit(ctx)
}

func saveRepo(ctx context.Context, tx pgx.Tx, repo github.Repo, checkedAt time.Time) (int64, error) {
	var language *string // nil when GitHub has not detected one
	if repo.PrimaryLanguage != nil {
		language = &repo.PrimaryLanguage.Name
	}

	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO repos (github_id, full_name, language, stars, last_push, checked_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (github_id) DO UPDATE SET
			full_name  = EXCLUDED.full_name,
			language   = EXCLUDED.language,
			stars      = EXCLUDED.stars,
			last_push  = EXCLUDED.last_push,
			checked_at = EXCLUDED.checked_at
		RETURNING id`,
		repo.ID, repo.NameWithOwner, language, repo.StargazerCount, repo.PushedAt, checkedAt,
	).Scan(&id)
	return id, err
}

// saveLabels makes our saved labels match the ones on GitHub now. Names are
// kept in lower case, because projects write "Docs" and "docs".
func saveLabels(ctx context.Context, tx pgx.Tx, issueID int64, issue github.Issue) error {
	names := []string{} // not nil, so an issue without labels loses its old ones
	for _, label := range issue.Labels.Nodes {
		names = append(names, strings.ToLower(label.Name))
	}

	_, err := tx.Exec(ctx,
		`DELETE FROM issue_labels WHERE issue_id = $1 AND name <> ALL($2)`, issueID, names)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO issue_labels (issue_id, name)
		SELECT $1, unnest($2::text[])
		ON CONFLICT DO NOTHING`, issueID, names)
	return err
}

// UncheckedOpenIssues returns the GitHub IDs of saved open issues that have
// not been checked since the given time.
func UncheckedOpenIssues(ctx context.Context, conn *pgx.Conn, since time.Time) ([]string, error) {
	rows, err := conn.Query(ctx,
		`SELECT github_id FROM issues WHERE state = 'OPEN' AND checked_at < $1`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// MarkGone records issues that GitHub no longer shows, such as deleted ones.
func MarkGone(ctx context.Context, conn *pgx.Conn, githubIDs []string, checkedAt time.Time) error {
	_, err := conn.Exec(ctx,
		`UPDATE issues SET state = 'GONE', checked_at = $2 WHERE github_id = ANY($1)`,
		githubIDs, checkedAt)
	return err
}
