-- When we last read a project's docs; NULL if we do not keep them.
ALTER TABLE repos ADD COLUMN docs_read_at TIMESTAMPTZ;
