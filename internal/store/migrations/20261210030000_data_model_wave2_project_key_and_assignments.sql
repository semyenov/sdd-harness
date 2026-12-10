-- +goose Up
-- 1. Move project_key onto tasks, backfill from project_task_keys, and drop project_task_keys.
ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS project_key TEXT NOT NULL DEFAULT '';

UPDATE tasks t
SET project_key = p.project_key,
    ticket_key = p.ticket_key
FROM project_task_keys p
WHERE p.task_id = t.id;

CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_project_ticket_key
    ON tasks (project_key, ticket_key)
    WHERE ticket_key <> '';

DROP TABLE IF EXISTS project_task_keys;

-- 2. Create normalized task_assignments table and indexes.
CREATE TABLE IF NOT EXISTS task_assignments (
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    requirement_ref TEXT NOT NULL,
    assignee_actor_id TEXT NOT NULL DEFAULT '',
    reviewer_actor_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    coverage_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, requirement_ref)
);

CREATE INDEX IF NOT EXISTS idx_task_assignments_assignee
    ON task_assignments (assignee_actor_id, status);

CREATE INDEX IF NOT EXISTS idx_task_assignments_reviewer
    ON task_assignments (reviewer_actor_id, status);

-- 3. Backfill task_assignments from task_workflows.record->'assignments'.
INSERT INTO task_assignments (
    task_id,
    requirement_ref,
    assignee_actor_id,
    reviewer_actor_id,
    status,
    coverage_json,
    updated_at
)
SELECT
    w.task_id,
    a.key,
    COALESCE(a.value->>'assignee', ''),
    CASE
        WHEN COALESCE(w.record->'pending'->>'reviewer', '') <> ''
             AND (COALESCE(w.record->'pending'->>'assignment', '') = '' OR w.record->'pending'->>'assignment' = a.key)
        THEN w.record->'pending'->>'reviewer'
        ELSE ''
    END,
    COALESCE(NULLIF(a.value->>'status', ''), 'pending'),
    COALESCE(NULLIF(a.value->'coverage', 'null'::jsonb), '{}'::jsonb),
    now()
FROM task_workflows w
CROSS JOIN LATERAL jsonb_each(COALESCE(NULLIF(w.record->'assignments', 'null'::jsonb), '{}'::jsonb)) a
ON CONFLICT (task_id, requirement_ref) DO UPDATE SET
    assignee_actor_id = EXCLUDED.assignee_actor_id,
    reviewer_actor_id = EXCLUDED.reviewer_actor_id,
    status = EXCLUDED.status,
    coverage_json = EXCLUDED.coverage_json,
    updated_at = EXCLUDED.updated_at;

-- 4. Backfill workflow assignees and pending reviewers into task_subscriptions.
INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT DISTINCT ta.task_id, ta.assignee_actor_id || '@human', 'human', ta.assignee_actor_id, 'acl_backfill'
FROM task_assignments ta
JOIN actors a ON a.id = ta.assignee_actor_id
WHERE ta.assignee_actor_id <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT DISTINCT w.task_id, (w.record->'pending'->>'reviewer') || '@human', 'human', w.record->'pending'->>'reviewer', 'acl_backfill'
FROM task_workflows w
JOIN actors a ON a.id = (w.record->'pending'->>'reviewer')
WHERE COALESCE(w.record->'pending'->>'reviewer', '') <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

-- +goose Down
DROP INDEX IF EXISTS idx_task_assignments_reviewer;
DROP INDEX IF EXISTS idx_task_assignments_assignee;
DROP TABLE IF EXISTS task_assignments;

CREATE TABLE IF NOT EXISTS project_task_keys (
    project_key TEXT NOT NULL,
    ticket_key TEXT NOT NULL,
    task_id UUID NOT NULL UNIQUE REFERENCES tasks(id),
    PRIMARY KEY (project_key, ticket_key)
);

INSERT INTO project_task_keys (project_key, ticket_key, task_id)
SELECT project_key, ticket_key, id
FROM tasks
WHERE project_key <> '' AND ticket_key <> ''
ON CONFLICT (project_key, ticket_key) DO NOTHING;

DROP INDEX IF EXISTS uq_tasks_project_ticket_key;
ALTER TABLE tasks DROP COLUMN IF EXISTS project_key;
