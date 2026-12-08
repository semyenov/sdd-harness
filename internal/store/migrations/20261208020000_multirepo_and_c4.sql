-- +goose Up
CREATE TABLE IF NOT EXISTS repositories (
    repo_id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL DEFAULT '',
    default_branch TEXT NOT NULL DEFAULT 'main',
    kind TEXT NOT NULL DEFAULT 'service',
    stack TEXT NOT NULL DEFAULT 'go',
    remote_urls JSONB NOT NULL DEFAULT '[]'::jsonb,
    architecture_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    architecture_sha256 TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS repo_dependencies (
    consumer_repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    provider_repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    contract_slug TEXT NOT NULL,
    pinned_sha256 TEXT NOT NULL DEFAULT '',
    drifted BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (consumer_repo_id, provider_repo_id, contract_slug)
);

CREATE INDEX IF NOT EXISTS idx_repo_dependencies_provider ON repo_dependencies (provider_repo_id, contract_slug);

CREATE TABLE IF NOT EXISTS task_repositories (
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'affected' CHECK (role IN ('primary', 'affected', 'provider', 'consumer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (task_id, repo_id)
);

CREATE INDEX IF NOT EXISTS idx_task_repositories_repo ON task_repositories (repo_id);

ALTER TABLE specs ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT '';
ALTER TABLE specs ADD COLUMN IF NOT EXISTS spec_kind TEXT NOT NULL DEFAULT 'internal' CHECK (spec_kind IN ('internal', 'contract'));
ALTER TABLE specs DROP CONSTRAINT IF EXISTS specs_slug_key;
ALTER TABLE specs ADD CONSTRAINT specs_repo_slug_key UNIQUE (repo_name, slug);
CREATE INDEX IF NOT EXISTS idx_specs_repo_name ON specs (repo_name, updated_at DESC);

ALTER TABLE action_pages ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_action_pages_repo_name ON action_pages (repo_name, created_at DESC);

ALTER TABLE proposals ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_proposals_repo_name ON proposals (repo_name, created_at DESC);

ALTER TABLE capability_maintainers ADD COLUMN IF NOT EXISTS repo_name TEXT NOT NULL DEFAULT '';
ALTER TABLE capability_maintainers DROP CONSTRAINT IF EXISTS capability_maintainers_pkey;
ALTER TABLE capability_maintainers ADD PRIMARY KEY (repo_name, capability);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT slug FROM specs GROUP BY slug HAVING COUNT(*) > 1) THEN
        RAISE EXCEPTION 'cannot downgrade specs: duplicate slugs exist across repositories';
    END IF;
    IF EXISTS (SELECT capability FROM capability_maintainers GROUP BY capability HAVING COUNT(*) > 1) THEN
        RAISE EXCEPTION 'cannot downgrade capability_maintainers: duplicate capabilities exist across repositories';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE capability_maintainers DROP CONSTRAINT IF EXISTS capability_maintainers_pkey;
ALTER TABLE capability_maintainers ADD PRIMARY KEY (capability);
ALTER TABLE capability_maintainers DROP COLUMN IF EXISTS repo_name;

DROP INDEX IF EXISTS idx_proposals_repo_name;
ALTER TABLE proposals DROP COLUMN IF EXISTS repo_name;

DROP INDEX IF EXISTS idx_action_pages_repo_name;
ALTER TABLE action_pages DROP COLUMN IF EXISTS repo_name;

DROP INDEX IF EXISTS idx_specs_repo_name;
ALTER TABLE specs DROP CONSTRAINT IF EXISTS specs_repo_slug_key;
ALTER TABLE specs ADD CONSTRAINT specs_slug_key UNIQUE (slug);
ALTER TABLE specs DROP COLUMN IF EXISTS spec_kind;
ALTER TABLE specs DROP COLUMN IF EXISTS repo_name;

DROP INDEX IF EXISTS idx_task_repositories_repo;
DROP TABLE IF EXISTS task_repositories;

DROP INDEX IF EXISTS idx_repo_dependencies_provider;
DROP TABLE IF EXISTS repo_dependencies;

DROP TABLE IF EXISTS repositories;
