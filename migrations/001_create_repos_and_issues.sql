CREATE TABLE repos (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    github_id  TEXT NOT NULL UNIQUE,
    full_name  TEXT NOT NULL,
    language   TEXT,
    stars      INT NOT NULL,
    last_push  TIMESTAMPTZ,
    checked_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE issues (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    github_id  TEXT NOT NULL UNIQUE,
    repo_id    BIGINT NOT NULL REFERENCES repos(id),
    number     INT NOT NULL,
    title      TEXT NOT NULL,
    url        TEXT NOT NULL,
    state      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL
);
