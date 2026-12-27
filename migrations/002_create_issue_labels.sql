CREATE TABLE issue_labels (
    issue_id BIGINT NOT NULL REFERENCES issues(id),
    name     TEXT NOT NULL,
    PRIMARY KEY (issue_id, name)
);
