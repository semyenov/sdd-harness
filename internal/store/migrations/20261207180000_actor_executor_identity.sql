-- +goose Up
ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS created_by_kind TEXT NOT NULL DEFAULT 'human' CHECK (created_by_kind IN ('human', 'agent', 'system'));
ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS created_by_agent TEXT NOT NULL DEFAULT '';
ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS created_by_session TEXT NOT NULL DEFAULT '';

ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS author_agent TEXT NOT NULL DEFAULT '';
ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS author_session TEXT NOT NULL DEFAULT '';

ALTER TABLE proposals
    ADD COLUMN IF NOT EXISTS author_kind TEXT NOT NULL DEFAULT 'human' CHECK (author_kind IN ('human', 'agent', 'system'));
ALTER TABLE proposals
    ADD COLUMN IF NOT EXISTS author_agent TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE proposals DROP COLUMN IF EXISTS author_agent;
ALTER TABLE proposals DROP COLUMN IF EXISTS author_kind;

ALTER TABLE task_messages DROP COLUMN IF EXISTS author_session;
ALTER TABLE task_messages DROP COLUMN IF EXISTS author_agent;

ALTER TABLE action_pages DROP COLUMN IF EXISTS created_by_session;
ALTER TABLE action_pages DROP COLUMN IF EXISTS created_by_agent;
ALTER TABLE action_pages DROP COLUMN IF EXISTS created_by_kind;
