-- When a pull request that says it solves the issue was merged, the newest one
-- if there are more. Some issues stay open after that. NULL if there is none, or
-- if the issue was reopened later.
ALTER TABLE issues ADD COLUMN merged_pull_at TIMESTAMPTZ;

-- The same labels as before, except that such an issue is "maybe taken". Its
-- since stays NULL, so an earlier "free" does not count as wrong: the pull
-- request may have solved only a part.
CREATE OR REPLACE VIEW issue_statuses AS
SELECT id AS issue_id,
       CASE
           WHEN state <> 'OPEN' OR assigned OR fresh_pull   THEN 'taken'
           WHEN comments_upto IS NULL                       THEN 'not checked'
           WHEN given_at   > now() - INTERVAL '30 days'     THEN 'taken'
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN 'maybe taken'
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN 'maybe taken'
           WHEN any_pull OR merged_pull_at IS NOT NULL      THEN 'maybe taken'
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
           WHEN merged_pull_at IS NOT NULL                  THEN 'a merged pull request may have solved it'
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
