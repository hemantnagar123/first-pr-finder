package db

import "context"

// SaveHistory adds a row for every issue whose status or reason is not the
// same as in its last row, and returns how many it added. It skips issues we
// have not read yet, and issues that were closed before we gave an answer. A nil
// repoIDs means all projects.
func SaveHistory(ctx context.Context, db DB, repoIDs []int64) (int64, error) {
	tag, err := db.Exec(ctx, `
		INSERT INTO status_history (issue_id, status, reason, reader, since, last_check)
		SELECT i.id, now.status, now.reason, i.comments_reader, now.since,
		       CASE WHEN last.status IS NOT NULL THEN r.answered_at END
		FROM issues i
		JOIN repos r            ON r.id = i.repo_id
		JOIN issue_statuses now ON now.issue_id = i.id
		LEFT JOIN LATERAL (
			SELECT status, reason
			FROM status_history
			WHERE issue_id = i.id
			ORDER BY seen_at DESC
			LIMIT 1
		) last ON true
		WHERE ($1::bigint[] IS NULL OR i.repo_id = ANY($1))
		  AND now.status <> 'not checked'
		  AND (i.state = 'OPEN' OR last.status IS NOT NULL)
		  AND (now.status, now.reason) IS DISTINCT FROM (last.status, last.reason)`, repoIDs)
	return tag.RowsAffected(), err
}
