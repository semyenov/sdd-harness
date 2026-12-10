-- +goose Up
-- 1. Targeted indexes for hot query paths.
CREATE INDEX IF NOT EXISTS idx_proposals_status_created
    ON proposals (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_action_pages_parent_msg
    ON action_pages (parent_message_id)
    WHERE parent_message_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_events_spec_id
    ON events (spec_id)
    WHERE spec_id <> '';

-- 2. Full-text search vectors and GIN indexes for task_messages and action_pages.
ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'A') ||
        setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'B')
    ) STORED;

CREATE INDEX IF NOT EXISTS idx_task_messages_search_vec
    ON task_messages USING GIN (search_vec);

ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', COALESCE(title, '')), 'A') ||
        setweight(to_tsvector('simple', COALESCE(subtitle, '')), 'B') ||
        setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'B') ||
        setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'C')
    ) STORED;

CREATE INDEX IF NOT EXISTS idx_action_pages_search_vec
    ON action_pages USING GIN (search_vec);

-- 3. Allow 'acl_backfill' in task_subscriptions.source and backfill existing task/action_page participants.
ALTER TABLE task_subscriptions
    DROP CONSTRAINT IF EXISTS task_subscriptions_source_check;

ALTER TABLE task_subscriptions
    ADD CONSTRAINT task_subscriptions_source_check
    CHECK (source IN ('auto', 'manual', 'acl_backfill'));

INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT t.id, t.created_by || '@human', 'human', t.created_by, 'acl_backfill'
FROM tasks t
JOIN actors a ON a.id = t.created_by
WHERE t.created_by <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT t.id, t.assignee_actor_id || '@human', 'human', t.assignee_actor_id, 'acl_backfill'
FROM tasks t
JOIN actors a ON a.id = t.assignee_actor_id
WHERE t.assignee_actor_id IS NOT NULL AND t.assignee_actor_id <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT ap.task_id, ap.created_by || '@human', 'human', ap.created_by, 'acl_backfill'
FROM action_pages ap
JOIN actors a ON a.id = ap.created_by
WHERE ap.task_id IS NOT NULL AND ap.created_by <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
SELECT ap.task_id, ap.recipient_actor_id || '@human', 'human', ap.recipient_actor_id, 'acl_backfill'
FROM action_pages ap
JOIN actors a ON a.id = ap.recipient_actor_id
WHERE ap.task_id IS NOT NULL AND ap.recipient_actor_id IS NOT NULL AND ap.recipient_actor_id <> ''
ON CONFLICT (task_id, subscriber_address) DO NOTHING;

-- +goose Down
DELETE FROM task_subscriptions WHERE source = 'acl_backfill';

ALTER TABLE task_subscriptions
    DROP CONSTRAINT IF EXISTS task_subscriptions_source_check;

ALTER TABLE task_subscriptions
    ADD CONSTRAINT task_subscriptions_source_check
    CHECK (source IN ('auto', 'manual'));

DROP INDEX IF EXISTS idx_action_pages_search_vec;
ALTER TABLE action_pages DROP COLUMN IF EXISTS search_vec;

DROP INDEX IF EXISTS idx_task_messages_search_vec;
ALTER TABLE task_messages DROP COLUMN IF EXISTS search_vec;

DROP INDEX IF EXISTS idx_events_spec_id;
DROP INDEX IF EXISTS idx_action_pages_parent_msg;
DROP INDEX IF EXISTS idx_proposals_status_created;
