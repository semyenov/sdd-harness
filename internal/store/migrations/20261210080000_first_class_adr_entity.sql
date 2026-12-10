-- +goose Up
ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS project_id TEXT NOT NULL DEFAULT 'default';

ALTER TABLE repositories
    DROP CONSTRAINT IF EXISTS repositories_project_id_nonempty;

ALTER TABLE repositories
    ADD CONSTRAINT repositories_project_id_nonempty CHECK (project_id <> '');

CREATE INDEX IF NOT EXISTS idx_repositories_project_id
    ON repositories (project_id);

CREATE TABLE IF NOT EXISTS adrs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         TEXT NOT NULL CHECK (project_id <> ''),
    scope              TEXT NOT NULL CHECK (scope IN ('service', 'platform')),
    repo_name          TEXT NOT NULL DEFAULT '',
    source_path        TEXT NOT NULL DEFAULT '',
    adr_number         INTEGER,
    ticket_key         TEXT,
    title              TEXT NOT NULL CHECK (title <> ''),
    status             TEXT NOT NULL CHECK (status IN (
                           'draft', 'proposed', 'accepted', 'amended',
                           'superseded', 'deprecated', 'rejected'
                       )),
    body_md            TEXT NOT NULL DEFAULT '',
    affects_c4         JSONB NOT NULL DEFAULT '[]'::jsonb,
    evidence_refs      JSONB NOT NULL DEFAULT '[]'::jsonb,
    diagram_refs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    parse_warnings     JSONB NOT NULL DEFAULT '[]'::jsonb,
    source_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    current_sha256     TEXT NOT NULL DEFAULT '',
    approved_sha256    TEXT NOT NULL DEFAULT '',
    revision           INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT adrs_project_repo_source_unique UNIQUE (project_id, repo_name, source_path)
);

CREATE INDEX IF NOT EXISTS idx_adrs_project_status ON adrs (project_id, status);
CREATE INDEX IF NOT EXISTS idx_adrs_project_scope ON adrs (project_id, scope);
CREATE INDEX IF NOT EXISTS idx_adrs_project_repo ON adrs (project_id, repo_name);
CREATE INDEX IF NOT EXISTS idx_adrs_project_ticket ON adrs (project_id, ticket_key) WHERE ticket_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_adrs_affects_c4_gin ON adrs USING GIN (affects_c4);

CREATE TABLE IF NOT EXISTS adr_links (
    from_adr_id UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    to_adr_id   UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('supersedes', 'parent', 'relates_to')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (from_adr_id, to_adr_id, kind),
    CHECK (from_adr_id <> to_adr_id)
);

CREATE INDEX IF NOT EXISTS idx_adr_links_to ON adr_links (to_adr_id, kind);

-- +goose Down
DROP TABLE IF EXISTS adr_links;
DROP TABLE IF EXISTS adrs;
DROP INDEX IF EXISTS idx_repositories_project_id;
ALTER TABLE repositories DROP CONSTRAINT IF EXISTS repositories_project_id_nonempty;
ALTER TABLE repositories DROP COLUMN IF EXISTS project_id;
