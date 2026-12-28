-- How many of the pull requests we looked at got a bot's reply before the
-- team's answer.
ALTER TABLE repos ADD COLUMN bot_first_prs INT;

-- Replies now count only when they come from the project's team, so the next
-- run of cmd/measure replaces every project's numbers.
UPDATE repos SET measured_at = NULL;
