package db

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Section is a saved part of a project's docs.
type Section struct {
	ID      int64
	Path    string
	Anchor  string
	Heading string
	Text    string
}

// SectionsToEmbed returns sections without an embedding from this model, one
// project after the other, because a project is of no use before it is complete.
func SectionsToEmbed(ctx context.Context, db DB, model string, limit int) ([]Section, error) {
	rows, err := db.Query(ctx, `
		SELECT id, path, anchor, heading, text
		FROM doc_sections
		WHERE embedding_model IS DISTINCT FROM $1
		ORDER BY repo_id, id
		LIMIT $2`, model, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Section])
}

// SaveEmbeddings saves one vector for each section.
func SaveEmbeddings(ctx context.Context, db DB, model string, sections []Section, vectors [][]float32) error {
	var ids []int64
	var texts []string
	for i, section := range sections {
		ids = append(ids, section.ID)
		texts = append(texts, vectorText(vectors[i]))
	}
	_, err := db.Exec(ctx, `
		UPDATE doc_sections s
		SET embedding = new.vector::vector, embedding_model = $1
		FROM unnest($2::bigint[], $3::text[]) AS new (id, vector)
		WHERE s.id = new.id`, model, ids, texts)
	return err
}

// HasEmbeddings says whether every section of a project has an embedding from
// this model. If some were missing, the right one might be among them.
func HasEmbeddings(ctx context.Context, db DB, repoID int64, model string) (bool, error) {
	var all bool
	err := db.QueryRow(ctx, `
		SELECT coalesce(bool_and(embedding_model IS NOT DISTINCT FROM $2), false)
		FROM doc_sections WHERE repo_id = $1`, repoID, model).Scan(&all)
	return all, err
}

// SearchByMeaning returns the sections whose vectors point the most in the same
// direction as the question's, and how similar the best one is: 1 is the same
// direction. A project has few sections, so it compares all.
func SearchByMeaning(ctx context.Context, db DB, repoID int64, model string, question []float32, limit int) (sections []Section, best float64, err error) {
	rows, err := db.Query(ctx, `
		SELECT id, path, anchor, heading, text, 1 - (embedding <=> $3::text::vector)
		FROM doc_sections
		WHERE repo_id = $1 AND embedding_model = $2
		ORDER BY embedding <=> $3::text::vector, id
		LIMIT $4`, repoID, model, vectorText(question), limit)
	if err != nil {
		return nil, 0, err
	}
	var s Section
	var similarity float64
	_, err = pgx.ForEachRow(rows, []any{&s.ID, &s.Path, &s.Anchor, &s.Heading, &s.Text, &similarity}, func() error {
		if len(sections) == 0 {
			best = similarity
		}
		sections = append(sections, s)
		return nil
	})
	return sections, best, err
}

// SearchByWords returns the sections that share the most words with the question.
// One shared word is enough, because questions are never worded like the docs.
func SearchByWords(ctx context.Context, db DB, repoID int64, question string, limit int) ([]Section, error) {
	rows, err := db.Query(ctx, `
		SELECT s.id, s.path, s.anchor, s.heading, s.text
		FROM doc_sections s,
		     (SELECT replace(plainto_tsquery('english', $2)::text, ' & ', ' | ')::tsquery AS any_word) q
		WHERE s.repo_id = $1 AND s.search_text @@ q.any_word
		ORDER BY ts_rank(s.search_text, q.any_word, 1) DESC, s.id
		LIMIT $3`, repoID, question, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Section])
}

// vectorText writes a vector the way Postgres reads it: [0.1,0.2].
func vectorText(vector []float32) string {
	text := []byte{'['}
	for i, number := range vector {
		if i > 0 {
			text = append(text, ',')
		}
		text = strconv.AppendFloat(text, float64(number), 'g', -1, 32)
	}
	return string(append(text, ']'))
}
