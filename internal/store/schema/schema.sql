-- sqlc catalog. Goose migrations in ../migrations remain the schema applied to PostgreSQL.
CREATE TABLE actors (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    role TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE sources (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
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
    byte_size BIGINT NOT NULL,
    body_text TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE materials (
    id TEXT PRIMARY KEY,
    source_id TEXT REFERENCES sources(id) ON DELETE SET NULL,
    external_key TEXT NOT NULL,
    zone TEXT NOT NULL,
    exposure TEXT NOT NULL DEFAULT 'active',
    viking_uri TEXT NOT NULL,
    current_version_id TEXT,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, external_key)
);

CREATE TABLE material_versions (
    id TEXT PRIMARY KEY,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    title TEXT NOT NULL,
    search_body TEXT NOT NULL DEFAULT '',
    provenance_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_version TEXT NOT NULL DEFAULT '',
    toc_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    search_vec TSVECTOR,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE specs (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    source_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    current_sha256 TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft',
    approved_sha256 TEXT,
    approved_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE proposals (
    id TEXT PRIMARY KEY,
    spec_id TEXT REFERENCES specs(id) ON DELETE SET NULL,
    author_actor_id TEXT NOT NULL REFERENCES actors(id),
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    status TEXT NOT NULL DEFAULT 'pending',
    reviewed_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    published_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    task_uuid UUID,
    rejection_reason TEXT NOT NULL DEFAULT ''
);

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

CREATE TABLE task_material_pins (
    task_id UUID NOT NULL,
    material_id TEXT NOT NULL REFERENCES materials(id),
    version_id TEXT NOT NULL REFERENCES material_versions(id),
    PRIMARY KEY (task_id, material_id)
);

CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    ticket_key TEXT NOT NULL DEFAULT '',
    change_slug TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'in_review', 'done', 'archived')),
    phase TEXT NOT NULL DEFAULT 'spec' CHECK (phase IN ('spec', 'implement', 'review')),
    assignee_actor_id TEXT REFERENCES actors(id),
    created_by TEXT NOT NULL REFERENCES actors(id),
    spec_id TEXT REFERENCES specs(id),
    pinned_uris_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    revision BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tasks_change_slug ON tasks (change_slug) WHERE change_slug <> '';
ALTER TABLE task_material_pins
    ADD CONSTRAINT fk_task_material_pins_task FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE;
ALTER TABLE proposals
    ADD CONSTRAINT fk_proposals_task_uuid FOREIGN KEY (task_uuid) REFERENCES tasks(id) ON DELETE SET NULL;
CREATE INDEX idx_proposals_task_uuid ON proposals (task_uuid) WHERE task_uuid IS NOT NULL;

CREATE TABLE web_sessions (
    id TEXT PRIMARY KEY,
    session_token_hash TEXT NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
