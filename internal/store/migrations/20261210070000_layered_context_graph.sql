-- +goose Up
-- Layered context graph scoping: project_id, repo_id, and trust_level across repositories, materials, specs, and sources.

ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT 'default';

ALTER TABLE sources
    ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT 'default',
    ADD COLUMN IF NOT EXISTS repo_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS trust_level TEXT NOT NULL DEFAULT 'external_evidence'
        CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'));

ALTER TABLE materials
    ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT 'default',
    ADD COLUMN IF NOT EXISTS repo_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS trust_level TEXT NOT NULL DEFAULT 'external_evidence'
        CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'));

ALTER TABLE specs
    ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT 'default',
    ADD COLUMN IF NOT EXISTS repo_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS trust_level TEXT NOT NULL DEFAULT 'canonical'
        CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence'));

CREATE INDEX IF NOT EXISTS idx_repositories_project_id ON repositories (project_id, repo_id);
CREATE INDEX IF NOT EXISTS idx_sources_project_repo ON sources (project_id, repo_id);
CREATE INDEX IF NOT EXISTS idx_materials_project_repo ON materials (project_id, repo_id);
CREATE INDEX IF NOT EXISTS idx_materials_project_trust ON materials (project_id, trust_level);
CREATE INDEX IF NOT EXISTS idx_specs_project_repo ON specs (project_id, repo_id);
CREATE INDEX IF NOT EXISTS idx_specs_project_trust ON specs (project_id, trust_level);

-- Backfill repositories.project_id from architecture_json->>'project_id', else namespace of repo_id, else 'default'.
UPDATE repositories
SET project_id = CASE
    WHEN COALESCE(NULLIF(TRIM(architecture_json->>'project_id'), ''), '') <> ''
        THEN LOWER(TRIM(architecture_json->>'project_id'))
    WHEN POSITION('/' IN repo_id) > 1
        THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END
WHERE project_id = 'default' OR project_id = '';

-- Backfill specs.repo_id and specs.project_id.
UPDATE specs
SET repo_id = repo_name
WHERE repo_id = '' AND repo_name <> '';

UPDATE specs s
SET project_id = r.project_id
FROM repositories r
WHERE s.repo_id <> ''
  AND s.repo_id = r.repo_id
  AND r.project_id <> '';

UPDATE specs
SET project_id = CASE
    WHEN POSITION('/' IN repo_id) > 1 THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END
WHERE project_id = 'default' OR project_id = '';

-- Backfill sources.project_id from repositories or repo_id namespace.
UPDATE sources src
SET project_id = r.project_id
FROM repositories r
WHERE src.repo_id <> ''
  AND src.repo_id = r.repo_id
  AND r.project_id <> '';

UPDATE sources
SET project_id = CASE
    WHEN POSITION('/' IN repo_id) > 1 THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END
WHERE project_id = 'default' OR project_id = '';

-- Backfill materials.repo_id from current material_versions provenance_json when empty.
UPDATE materials m
SET repo_id = COALESCE(
    NULLIF(TRIM(mv.provenance_json->>'repo_id'), ''),
    NULLIF(TRIM(mv.provenance_json->>'repo'), ''),
    ''
)
FROM material_versions mv
WHERE m.repo_id = ''
  AND m.current_version_id IS NOT NULL
  AND m.current_version_id = mv.id;

-- Backfill materials.project_id from repositories, else repo_id namespace, else 'default'.
UPDATE materials m
SET project_id = r.project_id
FROM repositories r
WHERE m.repo_id <> ''
  AND m.repo_id = r.repo_id
  AND r.project_id <> '';

UPDATE materials
SET project_id = CASE
    WHEN POSITION('/' IN repo_id) > 1 THEN LOWER(SPLIT_PART(repo_id, '/', 1))
    ELSE 'default'
END
WHERE project_id = 'default' OR project_id = '';

-- +goose Down
DROP INDEX IF EXISTS idx_specs_project_trust;
DROP INDEX IF EXISTS idx_specs_project_repo;
DROP INDEX IF EXISTS idx_materials_project_trust;
DROP INDEX IF EXISTS idx_materials_project_repo;
DROP INDEX IF EXISTS idx_sources_project_repo;
DROP INDEX IF EXISTS idx_repositories_project_id;

ALTER TABLE specs
    DROP COLUMN IF EXISTS trust_level,
    DROP COLUMN IF EXISTS repo_id,
    DROP COLUMN IF EXISTS project_id;

ALTER TABLE materials
    DROP COLUMN IF EXISTS trust_level,
    DROP COLUMN IF EXISTS repo_id,
    DROP COLUMN IF EXISTS project_id;

ALTER TABLE sources
    DROP COLUMN IF EXISTS trust_level,
    DROP COLUMN IF EXISTS repo_id,
    DROP COLUMN IF EXISTS project_id;

ALTER TABLE repositories
    DROP COLUMN IF EXISTS project_id;
