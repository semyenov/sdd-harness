-- +goose Up
-- 1. Первоклассная таблица agent_sessions и привязка agent_leases.session_id.
CREATE TABLE IF NOT EXISTS agent_sessions (
    id           TEXT PRIMARY KEY,
    actor_id     TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    agent_kind   TEXT NOT NULL DEFAULT '',
    repo_name    TEXT NOT NULL DEFAULT '',
    worktree_key TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'idle', 'ended')),
    started_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at     TIMESTAMPTZ NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_sessions_actor ON agent_sessions (actor_id, last_seen_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_sessions_status ON agent_sessions (status, last_seen_at DESC);

DELETE FROM agent_leases WHERE session_id = '';

INSERT INTO agent_sessions (id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at)
SELECT DISTINCT ON (session_id)
       session_id,
       actor_id,
       agent_kind,
       repo_name,
       worktree_key,
       CASE WHEN state IN ('released', 'idle') THEN 'idle' ELSE 'active' END,
       heartbeat_at,
       updated_at
FROM agent_leases
WHERE session_id <> ''
ORDER BY session_id, updated_at DESC
ON CONFLICT (id) DO NOTHING;

ALTER TABLE agent_leases
    DROP CONSTRAINT IF EXISTS fk_agent_leases_session;
ALTER TABLE agent_leases
    ADD CONSTRAINT fk_agent_leases_session
    FOREIGN KEY (session_id) REFERENCES agent_sessions(id) ON DELETE CASCADE;

-- 2. Перевод опциональных ссылок на акторов в action_pages и task_messages на nullable FK.
DROP INDEX IF EXISTS idx_action_pages_open_dedup;
DROP INDEX IF EXISTS idx_action_pages_recipient_status;
DROP INDEX IF EXISTS idx_task_messages_recipient_created;

ALTER TABLE action_pages
    ALTER COLUMN recipient_actor_id DROP DEFAULT,
    ALTER COLUMN recipient_actor_id DROP NOT NULL,
    ALTER COLUMN closed_by DROP DEFAULT,
    ALTER COLUMN closed_by DROP NOT NULL;

UPDATE action_pages
SET recipient_actor_id = NULL
WHERE recipient_actor_id = ''
   OR (recipient_actor_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM actors a WHERE a.id = action_pages.recipient_actor_id));

UPDATE action_pages
SET closed_by = NULL
WHERE closed_by = ''
   OR (closed_by IS NOT NULL AND NOT EXISTS (SELECT 1 FROM actors a WHERE a.id = action_pages.closed_by));

ALTER TABLE action_pages
    DROP CONSTRAINT IF EXISTS fk_action_pages_recipient_actor,
    DROP CONSTRAINT IF EXISTS fk_action_pages_closed_by;
ALTER TABLE action_pages
    ADD CONSTRAINT fk_action_pages_recipient_actor
        FOREIGN KEY (recipient_actor_id) REFERENCES actors(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_action_pages_closed_by
        FOREIGN KEY (closed_by) REFERENCES actors(id) ON DELETE SET NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND kind <> 'signoff' AND task_id IS NOT NULL AND recipient_actor_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_action_pages_recipient_status
    ON action_pages (recipient_actor_id, status, created_at DESC)
    WHERE recipient_actor_id IS NOT NULL;

ALTER TABLE task_messages
    ALTER COLUMN recipient_actor_id DROP DEFAULT,
    ALTER COLUMN recipient_actor_id DROP NOT NULL;

UPDATE task_messages
SET recipient_actor_id = NULL
WHERE recipient_actor_id = ''
   OR (recipient_actor_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM actors a WHERE a.id = task_messages.recipient_actor_id));

ALTER TABLE task_messages
    DROP CONSTRAINT IF EXISTS fk_task_messages_recipient_actor;
ALTER TABLE task_messages
    ADD CONSTRAINT fk_task_messages_recipient_actor
        FOREIGN KEY (recipient_actor_id) REFERENCES actors(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_task_messages_recipient_created
    ON task_messages (recipient_actor_id, created_at DESC)
    WHERE recipient_actor_id IS NOT NULL;

-- 3. Ссылочная целостность materials.current_version_id и publication_intents.
UPDATE materials
SET current_version_id = NULL
WHERE current_version_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM material_versions mv WHERE mv.id = materials.current_version_id);

ALTER TABLE materials
    DROP CONSTRAINT IF EXISTS fk_materials_current_version;
ALTER TABLE materials
    ADD CONSTRAINT fk_materials_current_version
        FOREIGN KEY (current_version_id) REFERENCES material_versions(id)
        ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE publication_intents
    ALTER COLUMN material_version_id DROP NOT NULL,
    ALTER COLUMN blob_sha256 DROP NOT NULL;

UPDATE publication_intents
SET material_version_id = NULL
WHERE material_version_id = ''
   OR (material_version_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM material_versions mv WHERE mv.id = publication_intents.material_version_id));

UPDATE publication_intents
SET blob_sha256 = NULL
WHERE blob_sha256 = ''
   OR (blob_sha256 IS NOT NULL AND NOT EXISTS (SELECT 1 FROM blobs b WHERE b.sha256 = publication_intents.blob_sha256));

ALTER TABLE publication_intents
    DROP CONSTRAINT IF EXISTS fk_publication_intents_version,
    DROP CONSTRAINT IF EXISTS fk_publication_intents_blob;
ALTER TABLE publication_intents
    ADD CONSTRAINT fk_publication_intents_version
        FOREIGN KEY (material_version_id) REFERENCES material_versions(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_publication_intents_blob
        FOREIGN KEY (blob_sha256) REFERENCES blobs(sha256);

-- +goose Down
ALTER TABLE publication_intents
    DROP CONSTRAINT IF EXISTS fk_publication_intents_blob,
    DROP CONSTRAINT IF EXISTS fk_publication_intents_version;
UPDATE publication_intents SET material_version_id = '' WHERE material_version_id IS NULL;
UPDATE publication_intents SET blob_sha256 = '' WHERE blob_sha256 IS NULL;
ALTER TABLE publication_intents
    ALTER COLUMN material_version_id SET NOT NULL,
    ALTER COLUMN blob_sha256 SET NOT NULL;

ALTER TABLE materials
    DROP CONSTRAINT IF EXISTS fk_materials_current_version;

DROP INDEX IF EXISTS idx_task_messages_recipient_created;
ALTER TABLE task_messages
    DROP CONSTRAINT IF EXISTS fk_task_messages_recipient_actor;
UPDATE task_messages SET recipient_actor_id = '' WHERE recipient_actor_id IS NULL;
ALTER TABLE task_messages
    ALTER COLUMN recipient_actor_id SET DEFAULT '',
    ALTER COLUMN recipient_actor_id SET NOT NULL;
CREATE INDEX IF NOT EXISTS idx_task_messages_recipient_created
    ON task_messages (recipient_actor_id, created_at DESC)
    WHERE recipient_actor_id <> '';

DROP INDEX IF EXISTS idx_action_pages_recipient_status;
DROP INDEX IF EXISTS idx_action_pages_open_dedup;
ALTER TABLE action_pages
    DROP CONSTRAINT IF EXISTS fk_action_pages_closed_by,
    DROP CONSTRAINT IF EXISTS fk_action_pages_recipient_actor;
UPDATE action_pages SET recipient_actor_id = '' WHERE recipient_actor_id IS NULL;
UPDATE action_pages SET closed_by = '' WHERE closed_by IS NULL;
ALTER TABLE action_pages
    ALTER COLUMN recipient_actor_id SET DEFAULT '',
    ALTER COLUMN recipient_actor_id SET NOT NULL,
    ALTER COLUMN closed_by SET DEFAULT '',
    ALTER COLUMN closed_by SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND kind <> 'signoff' AND task_id IS NOT NULL AND recipient_actor_id <> '';
CREATE INDEX IF NOT EXISTS idx_action_pages_recipient_status
    ON action_pages (recipient_actor_id, status, created_at DESC)
    WHERE recipient_actor_id <> '';

ALTER TABLE agent_leases
    DROP CONSTRAINT IF EXISTS fk_agent_leases_session;
DROP INDEX IF EXISTS idx_agent_sessions_status;
DROP INDEX IF EXISTS idx_agent_sessions_actor;
DROP TABLE IF EXISTS agent_sessions;
