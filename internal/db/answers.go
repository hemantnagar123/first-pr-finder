package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Answers returns the saved labels by comment ID. The questions map holds the
// fingerprint of what we would ask now, and answers to an older question, from
// before an edit or a model change, are left out.
func Answers(ctx context.Context, conn *pgx.Conn, questions map[string]string) (map[string]string, error) {
	var ids []string
	for id := range questions {
		ids = append(ids, id)
	}
	rows, err := conn.Query(ctx, `
		SELECT comment_id, label, question_hash
		FROM comment_answers
		WHERE comment_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}

	answers := map[string]string{}
	var id, label, hash string
	_, err = pgx.ForEachRow(rows, []any{&id, &label, &hash}, func() error {
		if hash == questions[id] {
			answers[id] = label
		}
		return nil
	})
	return answers, err
}

// SaveAnswer keeps one row per comment, so a new answer replaces the old one.
func SaveAnswer(ctx context.Context, conn *pgx.Conn, commentID, label, questionHash string) error {
	_, err := conn.Exec(ctx, `
		INSERT INTO comment_answers (comment_id, label, question_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (comment_id) DO UPDATE
		SET label = EXCLUDED.label, question_hash = EXCLUDED.question_hash, answered_at = now()`,
		commentID, label, questionHash)
	return err
}
