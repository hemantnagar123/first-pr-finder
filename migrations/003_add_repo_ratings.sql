-- How a project treats pull requests from people outside its team.
ALTER TABLE repos
    ADD COLUMN outsider_prs    INT,              -- how many we looked at
    ADD COLUMN outsider_merged INT,              -- how many of those were merged
    ADD COLUMN reply_hours     DOUBLE PRECISION, -- typical wait for a first reply; NULL if most got none
    ADD COLUMN measured_at     TIMESTAMPTZ;      -- NULL if never measured

-- The rule: at least 10 pull requests to judge from, a typical first reply
-- within 48 hours, and at least 30% merged. Only used to order projects, never
-- to hide them.
CREATE VIEW repo_ratings AS
SELECT id AS repo_id,
       CASE
           WHEN outsider_prs IS NULL OR outsider_prs < 10  THEN 'not enough data'
           WHEN reply_hours IS NULL OR reply_hours > 48    THEN 'slow to reply'
           WHEN outsider_merged * 100 < outsider_prs * 30  THEN 'merges few'
           ELSE 'good to newcomers'
       END AS rating
FROM repos;
