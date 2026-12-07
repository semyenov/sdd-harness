-- +goose Up
CREATE TABLE IF NOT EXISTS task_messages (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    parent_id uuid NULL REFERENCES task_messages(id) ON DELETE SET NULL,
    idempotency_key text NOT NULL DEFAULT '',
    author_actor_id text NOT NULL REFERENCES actors(id),
    author_kind text NOT NULL CHECK (author_kind IN ('human', 'agent', 'system')),
    recipient_actor_id text NOT NULL DEFAULT '',
    audience text NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted')),
    kind text NOT NULL CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note')),
    requirement_ref text NOT NULL DEFAULT '',
    version_ref text NOT NULL DEFAULT '',
    capability text NOT NULL DEFAULT '',
    action_page_id uuid NULL REFERENCES action_pages(id) ON DELETE SET NULL,
    decision_id text NOT NULL DEFAULT '',
    body_markdown text NOT NULL,
    content_sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_messages_idempotency
    ON task_messages (author_actor_id, idempotency_key)
    WHERE idempotency_key <> '';

CREATE INDEX IF NOT EXISTS idx_task_messages_task_created
    ON task_messages (task_id, created_at ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_task_messages_recipient_created
    ON task_messages (recipient_actor_id, created_at DESC)
    WHERE recipient_actor_id <> '';

CREATE INDEX IF NOT EXISTS idx_task_messages_quota
    ON task_messages (author_actor_id, recipient_actor_id, created_at DESC)
    WHERE author_kind = 'agent';

ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS recipient_actor_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS audience text NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted')),
    ADD COLUMN IF NOT EXISTS requirement_ref text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS version_ref text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS capability text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS parent_message_id uuid NULL REFERENCES task_messages(id) ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND task_id IS NOT NULL AND recipient_actor_id <> '';

CREATE INDEX IF NOT EXISTS idx_action_pages_recipient_status
    ON action_pages (recipient_actor_id, status, created_at DESC)
    WHERE recipient_actor_id <> '';

CREATE TABLE IF NOT EXISTS capability_maintainers (
    capability text PRIMARY KEY,
    reviewer_actor_id text NOT NULL REFERENCES actors(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS capability_maintainers;
DROP INDEX IF EXISTS idx_action_pages_recipient_status;
DROP INDEX IF EXISTS idx_action_pages_open_dedup;
ALTER TABLE action_pages
    DROP COLUMN IF EXISTS parent_message_id,
    DROP COLUMN IF EXISTS capability,
    DROP COLUMN IF EXISTS version_ref,
    DROP COLUMN IF EXISTS requirement_ref,
    DROP COLUMN IF EXISTS audience,
    DROP COLUMN IF EXISTS recipient_actor_id;
DROP TABLE IF EXISTS task_messages;
