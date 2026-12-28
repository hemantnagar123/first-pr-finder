-- The collector takes projects in turns: the ones that waited longest go first.
ALTER TABLE repos
    ADD COLUMN found_at    TIMESTAMPTZ, -- when GitHub's search last returned it
    ADD COLUMN visited_at  TIMESTAMPTZ, -- when it last had its turn; NULL if never
    ADD COLUMN answered_at TIMESTAMPTZ; -- when we last looked at all its issues without an error
UPDATE repos SET visited_at = checked_at;
CREATE INDEX issues_repo_id ON issues (repo_id);

-- When the pull requests from migration 009 were opened, the oldest one if
-- there are more.
ALTER TABLE issues
    ADD COLUMN linked_pull_opened   TIMESTAMPTZ,
    ADD COLUMN promised_pull_opened TIMESTAMPTZ;

ALTER TABLE status_history
    ADD COLUMN since      TIMESTAMPTZ, -- when what the answer is about happened, such as the claim
    ADD COLUMN last_check TIMESTAMPTZ; -- the last time we looked and still gave the answer before this one

-- The same labels as before. New is since, which is NULL if we do not know it.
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
       END AS reason,
       CASE
           WHEN state <> 'OPEN' OR assigned                 THEN NULL
           WHEN fresh_pull                                  THEN pull_opened
           WHEN comments_upto IS NULL                       THEN NULL
           WHEN given_at   > now() - INTERVAL '30 days'     THEN given_at
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN unclear_at
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN asked_at
           WHEN any_pull                                    THEN pull_opened
       END AS since
FROM issues
CROSS JOIN LATERAL (
    SELECT has_open_pr OR promised_pull_at IS NOT NULL AS any_pull,
           COALESCE(GREATEST(linked_pull_at, promised_pull_at) > now() - INTERVAL '6 months',
                    has_open_pr) AS fresh_pull,
           LEAST(linked_pull_opened, promised_pull_opened) AS pull_opened
) AS pull;

-- Every issue that we once called free. We were wrong if someone had claimed it,
-- or opened a pull request for it, before the last time we looked and still said
-- free. If it happened after that, we were right.
--
-- This finds only mistakes that we noticed later, so the real number is higher.
CREATE VIEW free_answers AS
SELECT issue_id,
       COALESCE(bool_or(next_status IN ('taken', 'maybe taken') AND next_reason <> 'closed'), false) AS taken_later,
       COALESCE(bool_or(next_since < next_last_check), false) AS wrong
FROM (
    SELECT issue_id, status,
           lead(status)     OVER answers AS next_status,
           lead(reason)     OVER answers AS next_reason,
           lead(since)      OVER answers AS next_since,
           lead(last_check) OVER answers AS next_last_check
    FROM status_history
    WINDOW answers AS (PARTITION BY issue_id ORDER BY seen_at)
) AS history
WHERE status = 'free'
GROUP BY issue_id;
