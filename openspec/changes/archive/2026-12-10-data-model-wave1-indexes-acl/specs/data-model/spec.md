# Delta Specification: Data Model Wave 1 (Indexes, FTS, and Subscription ACL)

## ADDED Requirements

### Requirement: Targeted Indexes for Hot Query Paths
The PostgreSQL schema SHALL provide indexes for proposals by status and creation time, action pages by parent message, and events by spec ID.

#### Scenario: Migration creates targeted indexes
- GIVEN a PostgreSQL 17 database with prior Goose migrations applied
- WHEN migration `20261210020000_data_model_wave1_indexes_and_acl.sql` is applied
- THEN indexes `idx_proposals_status_created`, `idx_action_pages_parent_msg`, and `idx_events_spec_id` exist in `pg_indexes`.

### Requirement: Full-Text Search Vectors on Task Messages and Action Pages
`task_messages` and `action_pages` SHALL maintain stored generated `search_vec TSVECTOR` columns indexed with GIN, and `ListTaskMessages` and `ListActionPages` SHALL match queries using `search_vec @@ plainto_tsquery('simple', $q)` with a safe substring fallback.

#### Scenario: Search matches via search_vec and preserves substring fallback
- GIVEN a task with a `task_message` and an `action_page` containing Cyrillic and punctuation characters
- WHEN `ListTaskMessages` and `ListActionPages` are called with a full-word or special-character query
- THEN matching records are returned using `search_vec @@ plainto_tsquery('simple', $q)` and substring fallback without regression.

### Requirement: Unified Participant ACL via task_subscriptions
Existing task and action page participants SHALL be backfilled into `task_subscriptions` with `source = 'acl_backfill'`, newly created or updated tasks and action pages SHALL auto-subscribe their participants (`created_by`, `assignee_actor_id`, `recipient_actor_id`), and `ListTaskMessages` and `ListActionPages` SHALL evaluate task-level participant ACL via `task_subscriptions`.

#### Scenario: Task creator and assignee gain restricted visibility via task_subscriptions
- GIVEN a task created by `dev-1` and later assigned to `dev-2` with a `restricted` task message and `restricted` action page
- WHEN `ListTaskMessages` and `ListActionPages` are queried with `EnforceACL=true` for `dev-1` and `dev-2`
- THEN both `dev-1` and `dev-2` have rows in `task_subscriptions` and can see the restricted items, while an unsubscribed non-admin actor `outsider` cannot.
