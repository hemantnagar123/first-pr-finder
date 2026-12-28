-- Every answer we gave about an issue, so we can check later how often we were
-- right. An issue gets a new row only when its status or reason changes. The
-- answer on any date is the last row before it.
CREATE TABLE status_history (
    issue_id BIGINT NOT NULL REFERENCES issues(id),
    seen_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    status   TEXT NOT NULL,
    reason   TEXT NOT NULL,
    reader   TEXT, -- which word rules and model read the comments
    PRIMARY KEY (issue_id, seen_at)
);
