-- +goose Up
ALTER TABLE task_messages DROP CONSTRAINT IF EXISTS task_messages_kind_check;
ALTER TABLE task_messages
    ADD CONSTRAINT task_messages_kind_check
    CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note', 'status_note', 'consult', 'draft_answer'));

ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS hop_count INTEGER NOT NULL DEFAULT 0 CHECK (hop_count >= 0 AND hop_count <= 2);

ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS delegation_root_id UUID NULL REFERENCES task_messages(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_task_messages_delegation_root
    ON task_messages (delegation_root_id, created_at ASC)
    WHERE delegation_root_id IS NOT NULL;

DROP INDEX IF EXISTS idx_action_pages_open_dedup;
CREATE UNIQUE INDEX idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND kind <> 'signoff' AND task_id IS NOT NULL AND recipient_actor_id <> '';

CREATE TABLE IF NOT EXISTS task_handoffs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id            UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    from_actor_id      TEXT NOT NULL REFERENCES actors(id),
    from_executor_kind TEXT NOT NULL DEFAULT 'human' CHECK (from_executor_kind IN ('human', 'agent')),
    from_agent_kind    TEXT NOT NULL DEFAULT '',
    from_session_id    TEXT NOT NULL DEFAULT '',
    to_actor_id        TEXT NOT NULL REFERENCES actors(id),
    capability         TEXT NOT NULL DEFAULT '',
    worktree_key       TEXT NOT NULL DEFAULT '',
    transfer_lease     BOOLEAN NOT NULL DEFAULT FALSE,
    status             TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'completed', 'declined')),
    summary            TEXT NOT NULL,
    context_refs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    resolution_note    TEXT NOT NULL DEFAULT '',
    accepted_by        TEXT NULL REFERENCES actors(id),
    accepted_at        TIMESTAMPTZ NULL,
    resolved_by        TEXT NULL REFERENCES actors(id),
    resolved_at        TIMESTAMPTZ NULL,
    message_id         UUID NULL REFERENCES task_messages(id) ON DELETE SET NULL,
    idempotency_key    TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_handoffs_task_status
    ON task_handoffs (task_id, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_task_handoffs_to_status
    ON task_handoffs (to_actor_id, status, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_handoffs_idempotency
    ON task_handoffs (task_id, from_actor_id, idempotency_key)
    WHERE idempotency_key <> '';

-- +goose Down
DROP INDEX IF EXISTS idx_task_handoffs_idempotency;
DROP INDEX IF EXISTS idx_task_handoffs_to_status;
DROP INDEX IF EXISTS idx_task_handoffs_task_status;
DROP TABLE IF EXISTS task_handoffs;

DELETE FROM action_pages WHERE kind = 'signoff' AND status = 'open';
DROP INDEX IF EXISTS idx_action_pages_open_dedup;
CREATE UNIQUE INDEX idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND task_id IS NOT NULL AND recipient_actor_id <> '';

DROP INDEX IF EXISTS idx_task_messages_delegation_root;
ALTER TABLE task_messages DROP COLUMN IF EXISTS delegation_root_id;
ALTER TABLE task_messages DROP COLUMN IF EXISTS hop_count;

DELETE FROM task_messages WHERE kind IN ('consult', 'draft_answer');
ALTER TABLE task_messages DROP CONSTRAINT IF EXISTS task_messages_kind_check;
ALTER TABLE task_messages
    ADD CONSTRAINT task_messages_kind_check
    CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note', 'status_note'));
