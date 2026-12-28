package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// SaveHistory adds a row for every issue whose status or reason is not the
// same as in its last row, and returns how many it added. It skips issues we
// have not read yet, and issues that were closed before we gave an answer.
func SaveHistory(ctx context.Context, conn *pgx.Conn) (int64, error) {
	tag, err := conn.Exec(ctx, `
		INSERT INTO status_history (issue_id, status, reason, reader)
		SELECT i.id, now.status, now.reason, i.comments_reader
		FROM issues i
		JOIN issue_statuses now ON now.issue_id = i.id
		LEFT JOIN LATERAL (
			SELECT status, reason
			FROM status_history
			WHERE issue_id = i.id
			ORDER BY seen_at DESC
			LIMIT 1
		) last ON true
		WHERE now.status <> 'not checked'
		  AND (i.state = 'OPEN' OR last.status IS NOT NULL)
		  AND (now.status, now.reason) IS DISTINCT FROM (last.status, last.reason)`)
	return tag.RowsAffected(), err
}
