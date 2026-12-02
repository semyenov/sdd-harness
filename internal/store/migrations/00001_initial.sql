-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
-- +goose StatementBegin
DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS vector;
EXCEPTION WHEN OTHERS THEN
    -- Allow booting on standard postgres:17/18 images when pgvector is not installed.
    NULL;
END
$$;
-- +goose StatementEnd

CREATE TABLE actors (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member', 'viewer')),
    token_hash TEXT NOT NULL UNIQUE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE sources (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('git', 'confluence_dc')),
    name TEXT NOT NULL UNIQUE,
    config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_synced_at TIMESTAMPTZ,
    last_error TEXT,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE blobs (
    sha256 TEXT PRIMARY KEY,
    content_type TEXT NOT NULL DEFAULT 'text/markdown',
    byte_size BIGINT NOT NULL CHECK (byte_size >= 0),
    body_text TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE materials (
    id TEXT PRIMARY KEY,
    source_id TEXT REFERENCES sources(id) ON DELETE SET NULL,
    external_key TEXT NOT NULL,
    zone TEXT NOT NULL CHECK (zone IN ('confirmed', 'team', 'private')),
    exposure TEXT NOT NULL DEFAULT 'active' CHECK (exposure IN ('active', 'revoked')),
    viking_uri TEXT NOT NULL,
    current_version_id TEXT,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, external_key)
);

CREATE INDEX idx_materials_zone_exposure ON materials (zone, exposure);
CREATE INDEX idx_materials_external_key_trgm ON materials USING GIN (external_key gin_trgm_ops);

CREATE TABLE material_versions (
    id TEXT PRIMARY KEY,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    title TEXT NOT NULL,
    search_body TEXT NOT NULL DEFAULT '',
    provenance_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_version TEXT NOT NULL DEFAULT '',
    toc_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('russian', COALESCE(title, '')), 'A') ||
        setweight(to_tsvector('russian', COALESCE(search_body, '')), 'B')
    ) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_material_versions_material ON material_versions (material_id, created_at DESC);
CREATE INDEX idx_material_versions_search_vec ON material_versions USING GIN (search_vec);
CREATE INDEX idx_material_versions_title_trgm ON material_versions USING GIN (title gin_trgm_ops);

CREATE TABLE specs (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    source_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    current_sha256 TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'superseded')),
    approved_sha256 TEXT,
    approved_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_specs_status ON specs (status);

CREATE TABLE proposals (
    id TEXT PRIMARY KEY,
    spec_id TEXT REFERENCES specs(id) ON DELETE SET NULL,
    author_actor_id TEXT NOT NULL REFERENCES actors(id),
    kind TEXT NOT NULL CHECK (kind IN ('decision', 'note', 'spec_delta')),
    title TEXT NOT NULL,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    reviewed_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    published_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_proposals_status ON proposals (status, created_at DESC);

CREATE TABLE admissions (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    actor_id TEXT NOT NULL REFERENCES actors(id),
    repo_name TEXT NOT NULL,
    branch_name TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    spec_id TEXT REFERENCES specs(id) ON DELETE SET NULL,
    spec_sha256 TEXT NOT NULL DEFAULT '',
    checks_passed BOOLEAN NOT NULL,
    checks_summary_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_admissions_spec_commit ON admissions (spec_id, commit_sha);

CREATE TABLE events (
    seq BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    spec_id TEXT,
    revision BIGINT NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION notify_sdd_event() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('sdd_events', NEW.seq::text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_events_notify
AFTER INSERT ON events
FOR EACH ROW EXECUTE FUNCTION notify_sdd_event();

CREATE TABLE audit_events (
    id BIGSERIAL PRIMARY KEY,
    occurred_at TIMESTAMPTZ NOT NULL,
    actor_id TEXT NOT NULL,
    agent_kind TEXT NOT NULL,
    session_id TEXT NOT NULL,
    phase TEXT NOT NULL,
    hook_event TEXT NOT NULL,
    tool_name TEXT NOT NULL DEFAULT '',
    decision TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    file_path TEXT NOT NULL DEFAULT '',
    file_sha256 TEXT NOT NULL DEFAULT '',
    command_sha256 TEXT NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_audit_events_session ON audit_events (session_id, occurred_at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_events;
DROP TRIGGER IF EXISTS trg_events_notify ON events;
DROP FUNCTION IF EXISTS notify_sdd_event();
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS admissions;
DROP TABLE IF EXISTS proposals;
DROP TABLE IF EXISTS specs;
DROP TABLE IF EXISTS material_versions;
DROP TABLE IF EXISTS materials;
DROP TABLE IF EXISTS blobs;
DROP TABLE IF EXISTS sources;
DROP TABLE IF EXISTS actors;
