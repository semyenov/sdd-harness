# Proposal: Data Model Wave 1 -- Indexes, Full-Text Search, and Subscription ACL

## Problem

1. Several hot query paths in PostgreSQL (`proposals` filtered by status, `action_pages` linked by `parent_message_id`, `events` filtered by `spec_id`) lack targeted indexes.
2. Text search in `ListTaskMessages` and `ListActionPages` relies solely on unindexed `STRPOS(LOWER(...))` scans.
3. ACL checks in `ListTaskMessages` and `ListActionPages` join multiple participant tables (`tasks`, `action_pages`) on every query instead of using the indexed `task_subscriptions` table as the unified participant index.

## Proposed Solution

Implement Wave 1 of data model simplification as non-breaking, additive changes:

1. Add targeted B-tree/partial indexes on `proposals (status, created_at DESC)`, `action_pages (parent_message_id)`, and `events (spec_id)`.
2. Add generated `search_vec TSVECTOR` columns and GIN indexes on `task_messages` and `action_pages` using the `simple` text search configuration.
3. Extend `task_subscriptions.source` to allow `'acl_backfill'`, backfill existing task and action page participants (`tasks.created_by`, `tasks.assignee_actor_id`, `action_pages.created_by`, `action_pages.recipient_actor_id`), and auto-subscribe participants on task creation/update and action page creation.
4. Update `ListTaskMessages` and `ListActionPages` to query `search_vec @@ plainto_tsquery('simple', $q)` (with safe `STRPOS` substring fallback) and simplify participant ACL checks using `EXISTS (SELECT 1 FROM task_subscriptions ts WHERE ts.task_id = ... AND ts.actor_id = $v)`.

## Non-Goals

- Dropping legacy columns or tables (deferred to later waves).
- Removing workflow reviewer/assignee ACL checks from `task_workflows`.
