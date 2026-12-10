# Design: Data Model Wave 3 -- Remove Cyclic FKs and pinned_uris_json

## 1. Goose Migration (`20261210040000_data_model_wave3_fk_and_dedup.sql`)

### Backfill before dropping columns (idempotent & safe)
1. **`proposals.task_uuid` backfill:**
   ```sql
   UPDATE proposals p
   SET task_uuid = t.id
   FROM tasks t
   WHERE t.source_proposal_id = p.id
     AND p.task_uuid IS NULL;
   ```
   Then `DROP INDEX IF EXISTS uq_tasks_source_proposal_id;` and `ALTER TABLE tasks DROP COLUMN IF EXISTS source_proposal_id;`.
   Ensure `idx_proposals_task_uuid` exists (and enforce uniqueness on `proposals(task_uuid) WHERE task_uuid IS NOT NULL` or keep `idx_proposals_task_uuid` as defined).

2. **`action_pages.parent_message_id` backfill:**
   ```sql
   UPDATE action_pages ap
   SET parent_message_id = tm.id
   FROM task_messages tm
   WHERE tm.action_page_id = ap.id
     AND ap.parent_message_id IS NULL;
   ```
   Then `ALTER TABLE task_messages DROP COLUMN IF EXISTS action_page_id;`.

3. **`task_material_pins` backfill:**
   ```sql
   INSERT INTO task_material_pins (task_id, uri, pinned_by, pinned_at)
   SELECT t.id, elem.uri, COALESCE(NULLIF(t.created_by, ''), 'system'), COALESCE(t.updated_at, t.created_at, NOW())
   FROM tasks t
   CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(t.pinned_uris_json, '[]'::jsonb)) AS elem(uri)
   WHERE BTRIM(elem.uri) <> ''
   ON CONFLICT (task_id, uri) DO NOTHING;
   ```
   Then `ALTER TABLE tasks DROP COLUMN IF EXISTS pinned_uris_json;`.

## 2. Store & Queries Changes

- **`tasks` & `proposals`:**
  - `CreateTask`: inserts into `tasks` without `source_proposal_id` or `pinned_uris_json`. If `in.SourceProposalID != ""`, updates `proposals SET task_uuid = $task_id WHERE id = $proposal_id AND (task_uuid IS NULL OR task_uuid = $task_id)` (returning `ErrConflict` if already linked to another task). If `in.PinnedURIs` is non-empty, inserts into `task_material_pins`.
  - `GetTask` / `ListTasks` / `LookupProjectTask`: read `source_proposal_id` via `COALESCE((SELECT p.id FROM proposals p WHERE p.task_uuid = t.id ORDER BY p.updated_at DESC, p.id ASC LIMIT 1), '')`, and read `pinned_uris` from `task_material_pins` (via `COALESCE((SELECT jsonb_agg(mp.uri ORDER BY mp.pinned_at ASC, mp.uri ASC) FROM task_material_pins mp WHERE mp.task_id = t.id), '[]'::jsonb)` or `loadTaskPinnedURIs`).
  - `UpdateTask`: no longer reads or writes `tasks.pinned_uris_json`; syncs `task_material_pins` when `PinnedURIs` is provided.
  - `LinkProposalTask` (`internal/store/queries/task_subscriptions.sql` & `internal/store/task_subscriptions_postgres.go`): updates `proposals.task_uuid` directly (verifying no other proposal is already linked to `task_id` and that `proposal_id` is not already linked to another task), without touching `tasks.source_proposal_id`.

- **`task_messages` & `action_pages`:**
  - `CreateTaskMessage`: inserts into `task_messages` without `action_page_id`. If `msg.ActionPageID != ""`, updates `action_pages SET parent_message_id = $msg_id WHERE id = $page_id`.
  - `AttachTaskMessageActionPage`: updates `action_pages SET parent_message_id = $msg_id WHERE id = $page_id AND task_id = (SELECT task_id FROM task_messages WHERE id = $msg_id)` (replacing `UPDATE task_messages SET action_page_id = ...`).
  - `GetTaskMessage` / `ListTaskMessages` / `sqlc` queries: compute `action_page_id` via `COALESCE((SELECT ap.id::text FROM action_pages ap WHERE ap.parent_message_id = task_messages.id ORDER BY ap.created_at DESC, ap.id ASC LIMIT 1), '')` (using `idx_action_pages_parent_msg`).

- **`internal/store/schema/schema.sql` & `internal/store/queries/*.sql` & `internal/store/sqlcgen/`:**
  - Remove `source_proposal_id`, `uq_tasks_source_proposal_id`, `pinned_uris_json`, and `action_page_id` from `schema.sql`, `queries/*.sql`, and update `sqlcgen` Go files accordingly.
