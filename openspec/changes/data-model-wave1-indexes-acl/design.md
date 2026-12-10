# Design: Data Model Wave 1 -- Indexes, Full-Text Search, and Subscription ACL

## Database Migration

Migration: `internal/store/migrations/20261210020000_data_model_wave1_indexes_and_acl.sql`

### 1. Targeted Indexes

- `CREATE INDEX IF NOT EXISTS idx_proposals_status_created ON proposals (status, created_at DESC);`
- `CREATE INDEX IF NOT EXISTS idx_action_pages_parent_msg ON action_pages (parent_message_id) WHERE parent_message_id IS NOT NULL;`
- `CREATE INDEX IF NOT EXISTS idx_events_spec_id ON events (spec_id) WHERE spec_id <> '';`

### 2. Full-Text Search Vectors

- `task_messages.search_vec TSVECTOR GENERATED ALWAYS AS (setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'A') || setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'B')) STORED`
- `CREATE INDEX IF NOT EXISTS idx_task_messages_search_vec ON task_messages USING GIN (search_vec);`
- `action_pages.search_vec TSVECTOR GENERATED ALWAYS AS (setweight(to_tsvector('simple', COALESCE(title, '')), 'A') || setweight(to_tsvector('simple', COALESCE(subtitle, '')), 'B') || setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'B') || setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'C')) STORED`
- `CREATE INDEX IF NOT EXISTS idx_action_pages_search_vec ON action_pages USING GIN (search_vec);`

### 3. Task Subscriptions ACL Backfill

- Update `task_subscriptions.source` CHECK constraint to `CHECK (source IN ('auto', 'manual', 'acl_backfill'))`.
- Backfill into `task_subscriptions` with `subscriber_address = actor_id || '@human'`, `subscriber_kind = 'human'`, `source = 'acl_backfill'`, `ON CONFLICT DO NOTHING` from:
  - `tasks.created_by`
  - `tasks.assignee_actor_id` (where not null and non-empty)
  - `action_pages.created_by` (where `task_id IS NOT NULL`)
  - `action_pages.recipient_actor_id` (where `task_id IS NOT NULL` and `recipient_actor_id IS NOT NULL`)

## Store Layer Changes

1. `PGStore.CreateTask`: auto-subscribe `created_by` and `assignee_actor_id` (if set) to `task_subscriptions` with `source = 'auto'`.
2. `PGStore.UpdateTask`: when `assignee_actor_id` is set, auto-subscribe the assignee to `task_subscriptions` with `source = 'auto'`.
3. `PGStore.CreateActionPage`: when `task_id` is set, auto-subscribe `created_by` and `recipient_actor_id` (if set) to `task_subscriptions` with `source = 'auto'`.
4. `PGStore.ListTaskMessages`:
   - Search: `search_vec @@ plainto_tsquery('simple', $q)` with `STRPOS` fallback for partial substrings and linked task `ticket_key`/`title`.
   - ACL: replace `tasks` and `action_pages` participant `EXISTS` subqueries with `EXISTS (SELECT 1 FROM task_subscriptions ts WHERE ts.task_id = task_messages.task_id AND ts.actor_id = $v)`, retaining direct `author_actor_id`/`recipient_actor_id` and `task_workflows` checks.
5. `PGStore.ListActionPages`:
   - Search: `search_vec @@ plainto_tsquery('simple', $q)` with `STRPOS` fallback for partial substrings, `response_json->>'comment'`, and linked task `ticket_key`/`title`.
   - ACL: replace `tasks` participant `EXISTS` subquery with `task_id IS NOT NULL AND EXISTS (SELECT 1 FROM task_subscriptions ts WHERE ts.task_id = action_pages.task_id AND ts.actor_id = $v)`, retaining direct `created_by`/`recipient_actor_id` and `task_workflows` checks.
