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
// already have. All of them are saved, or none. It sends everything in one
// batch, because the live database is far away and every trip there takes time.
func SaveIssues(ctx context.Context, db DB, issues []github.Issue, checkedAt time.Time) error {
	batch := &pgx.Batch{}
	var saving []string // what each statement saves, for error messages
	queue := func(what, sql string, args ...any) {
		batch.Queue(sql, args...)
		saving = append(saving, what)
	}

	queued := map[string]bool{} // projects by GitHub's ID
	for _, issue := range issues {
		if repo := issue.Repository; !queued[repo.ID] {
			queued[repo.ID] = true
			var language *string // nil when GitHub has not detected one
			if repo.PrimaryLanguage != nil {
				language = &repo.PrimaryLanguage.Name
			}
			queue("project "+repo.NameWithOwner, saveRepo,
				repo.ID, repo.NameWithOwner, language, repo.StargazerCount, repo.PushedAt, checkedAt)
		}

		pulls := issue.OpenPulls()
		queue("issue "+issue.URL, saveIssue,
			issue.ID, issue.Repository.ID, issue.Number, issue.Title, issue.URL, issue.State,
			issue.CreatedAt, issue.UpdatedAt, checkedAt,
			issue.Assignees.TotalCount > 0, pulls.Open(), pulls.LastCode, pulls.Opened)

		// Lower case, because projects write "Docs" and "docs".
		labels := []string{} // not nil, so an issue without labels loses its old ones
		for _, label := range issue.Labels.Nodes {
			labels = append(labels, strings.ToLower(label.Name))
		}
		queue("labels of "+issue.URL, removeOldLabels, issue.ID, labels)
		queue("labels of "+issue.URL, addLabels, issue.ID, labels)
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after a successful Commit

	results := tx.SendBatch(ctx, batch)
	for _, what := range saving {
		if _, err := results.Exec(); err != nil {
			results.Close()
			return fmt.Errorf("save %s: %w", what, err)
		}
	}
	if err := results.Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const (
	saveRepo = `
		INSERT INTO repos (github_id, full_name, language, stars, last_push, checked_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (github_id) DO UPDATE SET
			full_name  = EXCLUDED.full_name,
			language   = EXCLUDED.language,
			stars      = EXCLUDED.stars,
			last_push  = EXCLUDED.last_push,
			checked_at = EXCLUDED.checked_at`

	saveIssue = `
		INSERT INTO issues (github_id, repo_id, number, title, url, state, created_at, updated_at, checked_at, assigned, has_open_pr, linked_pull_at, linked_pull_opened)
		VALUES ($1, (SELECT id FROM repos WHERE github_id = $2), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (github_id) DO UPDATE SET
			repo_id            = EXCLUDED.repo_id,
			number             = EXCLUDED.number,
			title              = EXCLUDED.title,
			url                = EXCLUDED.url,
			state              = EXCLUDED.state,
			updated_at         = EXCLUDED.updated_at,
			checked_at         = EXCLUDED.checked_at,
			assigned           = EXCLUDED.assigned,
			has_open_pr        = EXCLUDED.has_open_pr,
			linked_pull_at     = EXCLUDED.linked_pull_at,
			linked_pull_opened = EXCLUDED.linked_pull_opened`

	// Together, these make our saved labels match the ones on GitHub now.
	removeOldLabels = `
		DELETE FROM issue_labels
		WHERE issue_id = (SELECT id FROM issues WHERE github_id = $1) AND name <> ALL($2)`
	addLabels = `
		INSERT INTO issue_labels (issue_id, name)
		SELECT id, unnest($2::text[]) FROM issues WHERE github_id = $1
		ON CONFLICT DO NOTHING`
)

// UncheckedOpenIssues returns the GitHub IDs of the open issues of some projects
// that have not been checked since the given time.
func UncheckedOpenIssues(ctx context.Context, db DB, repoIDs []int64, since time.Time) ([]string, error) {
	rows, err := db.Query(ctx,
		`SELECT github_id FROM issues WHERE state = 'OPEN' AND repo_id = ANY($1) AND checked_at < $2`, repoIDs, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// MarkGone records issues that GitHub no longer shows, such as deleted ones.
func MarkGone(ctx context.Context, db DB, githubIDs []string, checkedAt time.Time) error {
	_, err := db.Exec(ctx,
		`UPDATE issues SET state = 'GONE', checked_at = $2 WHERE github_id = ANY($1)`,
		githubIDs, checkedAt)
	return err
}
