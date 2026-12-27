-- What the model said about a comment, so it never reads the same one twice.
-- The comment's text is not stored.
CREATE TABLE comment_answers (
    comment_id    TEXT PRIMARY KEY, -- GitHub's ID of the comment
    label         TEXT NOT NULL
                  CHECK (label IN ('asks', 'nothing', 'gives', 'gives_up', 'invites', 'reopens')),
    question_hash TEXT NOT NULL,    -- fingerprint of the model, its instructions and the comment
    answered_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Which word rules and model read the comments. When it changes, we read the
-- issue again, even if nothing happened on GitHub.
ALTER TABLE issues ADD COLUMN comments_reader TEXT;
