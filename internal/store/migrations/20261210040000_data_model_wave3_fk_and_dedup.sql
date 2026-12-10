-- +goose Up
-- 1. Break cyclic FK proposals <-> tasks: keep proposals.task_uuid (with idx_proposals_task_uuid),
--    backfill any missing proposals.task_uuid from tasks.source_proposal_id, then drop tasks.source_proposal_id.
UPDATE proposals p
SET task_uuid = t.id
FROM tasks t
WHERE t.source_proposal_id = p.id
  AND p.task_uuid IS NULL;

CREATE INDEX IF NOT EXISTS idx_proposals_task_uuid
    ON proposals (task_uuid)
    WHERE task_uuid IS NOT NULL;

DROP INDEX IF EXISTS uq_tasks_source_proposal_id;

ALTER TABLE tasks
    DROP COLUMN IF EXISTS source_proposal_id;

-- 2. Break cyclic FK task_messages <-> action_pages: keep action_pages.parent_message_id
--    (indexed by idx_action_pages_parent_msg), backfill any missing parent_message_id from
--    task_messages.action_page_id, then drop task_messages.action_page_id.
UPDATE action_pages ap
SET parent_message_id = tm.id
FROM task_messages tm
WHERE tm.action_page_id = ap.id
  AND ap.parent_message_id IS NULL;

ALTER TABLE task_messages
    DROP COLUMN IF EXISTS action_page_id;

-- 3. Remove duplicate tasks.pinned_uris_json: backfill any unmigrated material URIs into task_material_pins,
--    then drop tasks.pinned_uris_json.
INSERT INTO task_material_pins (task_id, material_id, version_id)
SELECT DISTINCT
    t.id,
    m.id,
    m.current_version_id
FROM tasks t
CROSS JOIN LATERAL jsonb_array_elements_text(COALESCE(t.pinned_uris_json, '[]'::jsonb)) AS elem(uri)
JOIN materials m ON m.viking_uri = BTRIM(elem.uri)
WHERE BTRIM(elem.uri) <> ''
  AND m.current_version_id IS NOT NULL
ON CONFLICT (task_id, material_id) DO NOTHING;

ALTER TABLE tasks
    DROP COLUMN IF EXISTS pinned_uris_json;

-- +goose Down
ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS pinned_uris_json JSONB NOT NULL DEFAULT '[]'::jsonb;

UPDATE tasks t
SET pinned_uris_json = COALESCE((
    SELECT jsonb_agg(m.viking_uri ORDER BY m.viking_uri ASC)
    FROM task_material_pins tp
    JOIN materials m ON m.id = tp.material_id
    WHERE tp.task_id = t.id
      AND m.viking_uri <> ''
), '[]'::jsonb);

ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS action_page_id UUID NULL REFERENCES action_pages(id) ON DELETE SET NULL;

UPDATE task_messages tm
SET action_page_id = ap.id
FROM action_pages ap
WHERE ap.parent_message_id = tm.id
  AND tm.action_page_id IS NULL;

ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS source_proposal_id TEXT REFERENCES proposals(id) ON DELETE SET NULL;

UPDATE tasks t
SET source_proposal_id = p.id
FROM proposals p
WHERE p.task_uuid = t.id
  AND t.source_proposal_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_source_proposal_id
    ON tasks (source_proposal_id)
    WHERE source_proposal_id IS NOT NULL;
