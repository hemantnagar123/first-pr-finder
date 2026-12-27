-- Some bots counted as people, which made projects look faster than they are.
-- The next run of cmd/measure replaces every project's numbers.
UPDATE repos SET measured_at = NULL;
