-- When the newest open pull request for an issue last got new code. An old,
-- forgotten one should not hide an issue forever. linked_pull_at is for the
-- pull requests GitHub links to the issue. It is empty until the next check, and
-- until then has_open_pr alone decides.
--
-- promised_pull_at is for the ones that only say "Fixes #123" in their text. It
-- has its own column, so that if that check fails, the last answer stays.
ALTER TABLE issues
    ADD COLUMN linked_pull_at   TIMESTAMPTZ,
    ADD COLUMN promised_pull_at TIMESTAMPTZ;

-- The same labels as before, except that a pull request without new code for 6
-- months makes an issue "maybe taken".
CREATE OR REPLACE VIEW issue_statuses AS
SELECT id AS issue_id,
       CASE
           WHEN state <> 'OPEN' OR assigned OR fresh_pull   THEN 'taken'
           WHEN comments_upto IS NULL                       THEN 'not checked'
           WHEN given_at   > now() - INTERVAL '30 days'     THEN 'taken'
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN 'maybe taken'
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN 'maybe taken'
           WHEN any_pull                                    THEN 'maybe taken'
           ELSE 'free'
       END AS status,
       CASE
           WHEN state <> 'OPEN'                             THEN 'closed'
           WHEN assigned                                    THEN 'assigned to someone'
           WHEN fresh_pull                                  THEN 'has an open pull request'
           WHEN comments_upto IS NULL                       THEN 'comments not read yet'
           WHEN given_at   > now() - INTERVAL '30 days'     THEN 'a maintainer gave it to someone'
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN 'a maintainer said yes to someone'
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN 'someone asked for it'
           WHEN any_pull                                    THEN 'has an old pull request'
           WHEN COALESCE(given_at, unclear_at, asked_at) IS NOT NULL
                                                            THEN 'claimed long ago, no work seen'
           ELSE 'nobody has asked for it'
       END AS reason
FROM issues
CROSS JOIN LATERAL (
    SELECT has_open_pr OR promised_pull_at IS NOT NULL AS any_pull,
           COALESCE(GREATEST(linked_pull_at, promised_pull_at) > now() - INTERVAL '6 months',
                    has_open_pr) AS fresh_pull
) AS pull;
