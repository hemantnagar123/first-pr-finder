-- What we know about who is working on an issue. No names are stored.
ALTER TABLE issues
    ADD COLUMN assigned      BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN has_open_pr   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN given_at      TIMESTAMPTZ, -- a maintainer gave it to someone
    ADD COLUMN unclear_at    TIMESTAMPTZ, -- a maintainer said yes, but not to whom
    ADD COLUMN asked_at      TIMESTAMPTZ, -- someone asked for it
    ADD COLUMN comments_upto TIMESTAMPTZ; -- updated_at when we last read the comments

-- The label for each issue. The strongest clue comes first. It is worked out on
-- every read, so claims run out by themselves as time passes.
CREATE VIEW issue_statuses AS
SELECT id AS issue_id,
       CASE
           WHEN state <> 'OPEN' OR assigned OR has_open_pr  THEN 'taken'
           WHEN comments_upto IS NULL                       THEN 'not checked'
           WHEN given_at   > now() - INTERVAL '30 days'     THEN 'taken'
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN 'maybe taken'
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN 'maybe taken'
           ELSE 'free'
       END AS status,
       CASE
           WHEN state <> 'OPEN'                             THEN 'closed'
           WHEN assigned                                    THEN 'assigned to someone'
           WHEN has_open_pr                                 THEN 'has an open pull request'
           WHEN comments_upto IS NULL                       THEN 'comments not read yet'
           WHEN given_at   > now() - INTERVAL '30 days'     THEN 'a maintainer gave it to someone'
           WHEN unclear_at > now() - INTERVAL '30 days'     THEN 'a maintainer said yes to someone'
           WHEN asked_at   > now() - INTERVAL '14 days'     THEN 'someone asked for it'
           WHEN COALESCE(given_at, unclear_at, asked_at) IS NOT NULL
                                                            THEN 'claimed long ago, no work seen'
           ELSE 'nobody has asked for it'
       END AS reason
FROM issues;
