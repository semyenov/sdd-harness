-- +goose Up
-- SDD-101 Wave 1: repositories.repo_slug uniqueness, spec_revisions immutable history,
-- and case-insensitive tasks (project_key, ticket_key) uniqueness with project_key backfill.

-- 1. Repositories: normalize project_id, add repo_slug, backfill from last segment of repo_id,
--    and enforce non-empty + UNIQUE (project_id, repo_slug).
ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS repo_slug TEXT NOT NULL DEFAULT '';

UPDATE repositories
SET project_id = CASE
    WHEN COALESCE(NULLIF(TRIM(project_id), ''), '') <> '' THEN LOWER(TRIM(project_id))
    WHEN COALESCE(NULLIF(TRIM(architecture_json->>'project_id'), ''), '') <> '' THEN LOWER(TRIM(architecture_json->>'project_id'))
    WHEN POSITION('/' IN repo_id) > 1 THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END;

UPDATE repositories
SET repo_slug = LOWER(
    CASE
        WHEN POSITION('/' IN TRIM(BOTH '/' FROM repo_id)) > 0
            THEN REGEXP_REPLACE(TRIM(BOTH '/' FROM repo_id), '^.*/', '')
        ELSE TRIM(BOTH '/' FROM repo_id)
    END
)
WHERE repo_slug = '';

ALTER TABLE repositories
    DROP CONSTRAINT IF EXISTS repositories_repo_slug_nonempty;
ALTER TABLE repositories
    ADD CONSTRAINT repositories_repo_slug_nonempty CHECK (repo_slug <> '');

CREATE UNIQUE INDEX IF NOT EXISTS uq_repositories_project_slug
    ON repositories (project_id, repo_slug);

-- 2. Immutable spec_revisions table + idempotent backfill for pre-existing specs.
CREATE TABLE IF NOT EXISTS spec_revisions (
    id                  TEXT PRIMARY KEY,
    spec_id             TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    revision            BIGINT NOT NULL CHECK (revision >= 1),
    status              TEXT NOT NULL CHECK (status IN ('draft', 'approved', 'superseded')),
    content_sha256      TEXT NOT NULL DEFAULT '',
    material_version_id TEXT NULL REFERENCES material_versions(id) ON DELETE SET NULL,
    body_markdown       TEXT NOT NULL DEFAULT '',
    approved_at         TIMESTAMPTZ NULL,
    approved_by         TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_spec_revisions_spec_revision UNIQUE (spec_id, revision)
);

CREATE INDEX IF NOT EXISTS idx_spec_revisions_spec_rev
    ON spec_revisions (spec_id, revision DESC);

INSERT INTO spec_revisions (
    id, spec_id, revision, status, content_sha256,
    material_version_id, body_markdown, approved_at, approved_by, created_at
)
SELECT
    gen_random_uuid()::text,
    sp.id,
    sp.revision,
    sp.status,
    sp.current_sha256,
    m.current_version_id,
    COALESCE(b.body_text, ''),
    sp.approved_at,
    sp.approved_by,
    sp.updated_at
FROM specs sp
LEFT JOIN materials m ON m.id = sp.source_material_id
LEFT JOIN material_versions mv ON mv.id = m.current_version_id
LEFT JOIN blobs b ON b.sha256 = mv.blob_sha256
ON CONFLICT (spec_id, revision) DO NOTHING;

-- 3. Tasks: normalize project_key, backfill empty project_key from primary task_repositories,
--    and convert uq_tasks_project_ticket_key to case-insensitive uniqueness.
UPDATE tasks
SET project_key = LOWER(TRIM(project_key))
WHERE project_key <> LOWER(TRIM(project_key));

UPDATE tasks t
SET project_key = r.project_id
FROM task_repositories tr
JOIN repositories r ON r.repo_id = tr.repo_id
WHERE tr.task_id = t.id
  AND tr.role = 'primary'
  AND t.project_key = ''
  AND r.project_id <> ''
  AND NOT EXISTS (
      SELECT 1
      FROM tasks conflict_t
      WHERE conflict_t.id <> t.id
        AND conflict_t.ticket_key <> ''
        AND LOWER(conflict_t.project_key) = LOWER(r.project_id)
        AND LOWER(conflict_t.ticket_key) = LOWER(t.ticket_key)
  );

DROP INDEX IF EXISTS uq_tasks_project_ticket_key;
CREATE UNIQUE INDEX uq_tasks_project_ticket_key
    ON tasks (LOWER(project_key), LOWER(ticket_key))
    WHERE ticket_key <> '';

-- +goose Down
DROP INDEX IF EXISTS uq_tasks_project_ticket_key;
CREATE UNIQUE INDEX uq_tasks_project_ticket_key
    ON tasks (project_key, ticket_key)
    WHERE ticket_key <> '';

DROP INDEX IF EXISTS idx_spec_revisions_spec_rev;
DROP TABLE IF EXISTS spec_revisions;

DROP INDEX IF EXISTS uq_repositories_project_slug;
ALTER TABLE repositories
    DROP CONSTRAINT IF EXISTS repositories_repo_slug_nonempty;
ALTER TABLE repositories
    DROP COLUMN IF EXISTS repo_slug;
