-- Questions about a project, answered only from its own docs.
CREATE EXTENSION IF NOT EXISTS vector;

ALTER TABLE repos
    ADD COLUMN docs_commit  TEXT, -- the commit we read the docs at; links point to it
    ADD COLUMN docs_version TEXT; -- fingerprint of the docs and the models that read them

-- The docs we read. A file with the same hash as last time is skipped.
CREATE TABLE doc_files (
    repo_id   BIGINT NOT NULL REFERENCES repos(id),
    path      TEXT NOT NULL,
    file_hash TEXT NOT NULL, -- GitHub's hash of the file
    PRIMARY KEY (repo_id, path)
);

-- One row per section. Deleting a file deletes its sections too.
CREATE TABLE doc_sections (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repo_id         BIGINT NOT NULL,
    path            TEXT NOT NULL,
    anchor          TEXT NOT NULL, -- GitHub's link to the heading, such as setup-1; '' above the first heading
    part            INT NOT NULL,  -- 1, 2, ... because long sections are split
    heading         TEXT NOT NULL,
    text            TEXT NOT NULL,
    text_hash       TEXT NOT NULL, -- fingerprint of the heading and text
    search_text     TSVECTOR NOT NULL
                    GENERATED ALWAYS AS (to_tsvector('english', heading || ' ' || text)) STORED,
    embedding       VECTOR,        -- NULL until it is made; no size yet, because it depends on the model
    embedding_model TEXT,          -- which model made it
    UNIQUE (repo_id, path, anchor, part),
    FOREIGN KEY (repo_id, path) REFERENCES doc_files (repo_id, path) ON DELETE CASCADE,
    CHECK ((embedding IS NULL) = (embedding_model IS NULL))
);

-- How many AI answers were used on a day. Every new question increases three
-- rows by one: the browser's, the network's and the whole site's.
CREATE TABLE daily_counts (
    day  DATE NOT NULL, -- in UTC, because the free AI limit resets at 00:00 UTC
    who  TEXT NOT NULL, -- 'site', 'browser:' + hash or 'network:' + hash; never a plain IP address
    used INT NOT NULL,
    PRIMARY KEY (day, who)
);

-- Answers we can give again without asking the model. When the docs or a model
-- change, so does docs_version, and the old answers no longer match.
CREATE TABLE saved_answers (
    repo_id       BIGINT NOT NULL REFERENCES repos(id),
    docs_version  TEXT NOT NULL,
    question_hash TEXT NOT NULL,  -- the question itself is not stored
    answer        TEXT,           -- NULL if the docs do not answer it
    links         JSONB NOT NULL, -- the sections it came from, or the closest ones
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (repo_id, docs_version, question_hash)
);
