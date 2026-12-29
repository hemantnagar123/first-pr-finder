package db

import (
	"context"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/docs"
	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/jackc/pgx/v5"
)

// DocsRepo is a project whose docs we keep.
type DocsRepo struct {
	ID       int64
	GitHubID string
	FullName string
	ReadAt   *time.Time // nil if we never read its docs
}

// ReposWithDocs returns the projects whose docs we keep: rated good, and with a
// free issue when we first read them. After that any open issue is enough, so
// that a project does not come and go with every issue. New ones with the most
// free issues go first, because more visitors will see them.
func ReposWithDocs(ctx context.Context, db DB, languages []string, limit int) ([]DocsRepo, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, r.github_id, r.full_name, r.docs_read_at
		FROM repos r
		JOIN repo_ratings g ON g.repo_id = r.id
		JOIN (SELECT i.repo_id, count(*) FILTER (WHERE s.status = 'free') AS free
		      FROM issues i
		      JOIN issue_statuses s ON s.issue_id = i.id
		      WHERE i.state = 'OPEN'
		      GROUP BY i.repo_id) AS open ON open.repo_id = r.id
		WHERE g.rating = 'good to newcomers' AND r.language = ANY($1)
		  AND (r.docs_read_at IS NOT NULL OR open.free > 0)
		ORDER BY r.docs_read_at IS NULL, open.free DESC, r.reply_hours, r.id
		LIMIT $2`, languages, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DocsRepo])
}

// DropDocs forgets the docs of all other projects, and returns how many there
// were. Nobody updates those any more, so their answers would become wrong.
func DropDocs(ctx context.Context, db DB, keep []int64) (int64, error) {
	tag, err := db.Exec(ctx, `
		WITH dropped AS (
			DELETE FROM doc_files WHERE repo_id <> ALL($1)
		)
		UPDATE repos
		SET docs_commit = NULL, docs_version = NULL, docs_read_at = NULL
		WHERE docs_read_at IS NOT NULL AND id <> ALL($1)`, keep)
	return tag.RowsAffected(), err
}

// DocHashes returns the saved file hashes of a project by path.
func DocHashes(ctx context.Context, db DB, repoID int64) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT path, file_hash FROM doc_files WHERE repo_id = $1`, repoID)
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	var path, hash string
	_, err = pgx.ForEachRow(rows, []any{&path, &hash}, func() error {
		hashes[path] = hash
		return nil
	})
	return hashes, err
}

// SaveDocs makes the saved docs of a project match files, all or nothing. Changed
// holds the sections of the files that are new or different, by path. A section
// with the same text keeps its embedding, because making one costs AI use.
func SaveDocs(ctx context.Context, db DB, repoID int64, commit string, files []github.File, changed map[string][]docs.Section) error {
	paths := []string{} // not nil, so that a project without docs loses its old ones
	for _, file := range files {
		paths = append(paths, file.Path)
	}

	batch := &pgx.Batch{}
	batch.Queue(`DELETE FROM doc_files WHERE repo_id = $1 AND path <> ALL($2)`, repoID, paths)
	for _, file := range files {
		sections, ok := changed[file.Path]
		if !ok {
			continue
		}
		var anchors, headings, texts, hashes []string
		var parts []int
		for _, s := range sections {
			anchors = append(anchors, s.Anchor)
			parts = append(parts, s.Part)
			headings = append(headings, s.Heading)
			texts = append(texts, s.Text)
			hashes = append(hashes, s.Hash())
		}
		batch.Queue(`
			INSERT INTO doc_files (repo_id, path, file_hash) VALUES ($1, $2, $3)
			ON CONFLICT (repo_id, path) DO UPDATE SET file_hash = EXCLUDED.file_hash`,
			repoID, file.Path, docs.FileHash(file))
		batch.Queue(`
			DELETE FROM doc_sections
			WHERE repo_id = $1 AND path = $2
			  AND NOT EXISTS (SELECT 1 FROM unnest($3::text[], $4::int[]) AS now (anchor, part)
			                  WHERE now.anchor = doc_sections.anchor AND now.part = doc_sections.part)`,
			repoID, file.Path, anchors, parts)
		batch.Queue(`
			INSERT INTO doc_sections (repo_id, path, anchor, part, heading, text, text_hash)
			SELECT $1, $2, * FROM unnest($3::text[], $4::int[], $5::text[], $6::text[], $7::text[])
			ON CONFLICT (repo_id, path, anchor, part) DO UPDATE SET
				heading = EXCLUDED.heading, text = EXCLUDED.text, text_hash = EXCLUDED.text_hash,
				embedding = NULL, embedding_model = NULL
			WHERE doc_sections.text_hash <> EXCLUDED.text_hash`,
			repoID, file.Path, anchors, parts, headings, texts, hashes)
	}
	batch.Queue(`
		UPDATE repos SET docs_commit = $2, docs_version = $3, docs_read_at = now() WHERE id = $1`,
		repoID, commit, docs.Version(files))

	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		return tx.SendBatch(ctx, batch).Close()
	})
}
