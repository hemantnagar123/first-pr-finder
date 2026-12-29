package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNoDocs means that we have not read the docs of a project.
var ErrNoDocs = errors.New("we have no docs of this project")

// Docs says which version of a project's docs we have.
type Docs struct {
	RepoID  int64
	Commit  string
	Version string
}

// FindDocs returns the docs of a project, or ErrNoDocs.
func FindDocs(ctx context.Context, db DB, fullName string) (Docs, error) {
	var d Docs
	err := db.QueryRow(ctx, `
		SELECT id, docs_commit, docs_version FROM repos
		WHERE full_name = $1 AND docs_commit IS NOT NULL AND docs_version IS NOT NULL`, fullName).
		Scan(&d.RepoID, &d.Commit, &d.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Docs{}, ErrNoDocs
	}
	return d, err
}

// SavedDocsAnswer returns an answer we gave before. The answer is nil if the docs did
// not have one.
func SavedDocsAnswer(ctx context.Context, db DB, docs Docs, questionHash string) (answer *string, links json.RawMessage, found bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT answer, links FROM saved_answers
		WHERE repo_id = $1 AND docs_version = $2 AND question_hash = $3`,
		docs.RepoID, docs.Version, questionHash).Scan(&answer, &links)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, false, nil
	}
	return answer, links, err == nil, err
}

// SaveDocsAnswer keeps an answer, so that the same question costs nothing next time.
func SaveDocsAnswer(ctx context.Context, db DB, docs Docs, questionHash string, answer *string, links json.RawMessage) error {
	_, err := db.Exec(ctx, `
		INSERT INTO saved_answers (repo_id, docs_version, question_hash, answer, links)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING`, docs.RepoID, docs.Version, questionHash, answer, links)
	return err
}

// Counter is somebody whose answers we count, and how many they get a day.
type Counter struct {
	Who   string
	Limit int
}

// CountAnswer adds one answer to every counter, or to none if one of them is at
// its limit. Then it returns that one's position, and otherwise -1. Checking and
// adding is one statement, so two requests cannot both take the last answer. The
// counters must always come in the same order, or two requests could wait for
// each other.
func CountAnswer(ctx context.Context, db DB, day time.Time, counters []Counter) (full int, err error) {
	errFull := errors.New("a counter is at its limit")
	full = -1
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for i, c := range counters {
			tag, err := tx.Exec(ctx, `
				INSERT INTO daily_counts AS c (day, who, used) VALUES ($1, $2, 1)
				ON CONFLICT (day, who) DO UPDATE SET used = c.used + 1 WHERE c.used < $3`,
				day, c.Who, c.Limit)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				full = i
				return errFull // takes back what we added before
			}
		}
		return nil
	})
	if errors.Is(err, errFull) {
		return full, nil
	}
	return -1, err
}

// UncountAnswer takes one answer back, because the visitor did not get one.
func UncountAnswer(ctx context.Context, db DB, day time.Time, counters []Counter) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, c := range counters {
			if _, err := tx.Exec(ctx, `
				UPDATE daily_counts SET used = used - 1 WHERE day = $1 AND who = $2 AND used > 0`,
				day, c.Who); err != nil {
				return err
			}
		}
		return nil
	})
}

// UsedAnswers returns how many answers each counter has used on a day.
func UsedAnswers(ctx context.Context, db DB, day time.Time, counters []Counter) ([]int, error) {
	var who []string
	for _, c := range counters {
		who = append(who, c.Who)
	}
	rows, err := db.Query(ctx, `
		SELECT coalesce(c.used, 0)
		FROM unnest($2::text[]) WITH ORDINALITY AS w (who, nth)
		LEFT JOIN daily_counts c ON c.day = $1 AND c.who = w.who
		ORDER BY w.nth`, day, who)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

// DropOldAnswers deletes counts of past days, and answers from docs that changed.
func DropOldAnswers(ctx context.Context, db DB) error {
	if _, err := db.Exec(ctx, `DELETE FROM daily_counts WHERE day < (now() AT TIME ZONE 'UTC')::date - 1`); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `
		DELETE FROM saved_answers a USING repos r
		WHERE r.id = a.repo_id AND r.docs_version IS DISTINCT FROM a.docs_version`)
	return err
}
