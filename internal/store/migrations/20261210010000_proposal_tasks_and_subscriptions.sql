-- +goose Up
ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS source_proposal_id TEXT REFERENCES proposals(id) ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_source_proposal_id
    ON tasks (source_proposal_id) WHERE source_proposal_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proposals_task_uuid
    ON proposals (task_uuid) WHERE task_uuid IS NOT NULL;

CREATE TABLE IF NOT EXISTS task_subscriptions (
    task_id            UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    subscriber_address TEXT        NOT NULL,
    subscriber_kind    TEXT        NOT NULL CHECK (subscriber_kind IN ('human', 'agent')),
    actor_id           TEXT        NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    session_id         TEXT        NOT NULL DEFAULT '',
    worktree_key       TEXT        NOT NULL DEFAULT '',
    source             TEXT        NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'manual')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, subscriber_address)
);

CREATE INDEX IF NOT EXISTS idx_task_subscriptions_actor
    ON task_subscriptions (actor_id, task_id);

CREATE INDEX IF NOT EXISTS idx_task_subscriptions_addr
    ON task_subscriptions (subscriber_address);

-- +goose Down
DROP INDEX IF EXISTS idx_task_subscriptions_addr;
DROP INDEX IF EXISTS idx_task_subscriptions_actor;
DROP TABLE IF EXISTS task_subscriptions;
DROP INDEX IF EXISTS uq_tasks_source_proposal_id;
ALTER TABLE tasks
    DROP COLUMN IF EXISTS source_proposal_id;
