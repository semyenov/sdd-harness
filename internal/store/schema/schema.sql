-- sqlc catalog. Goose migrations in ../migrations remain the schema applied to PostgreSQL.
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
    project_id TEXT NOT NULL DEFAULT 'default',
    repo_id TEXT NOT NULL DEFAULT '',
    trust_level TEXT NOT NULL DEFAULT 'external_evidence'
        CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence')),
    config_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_synced_at TIMESTAMPTZ,
    last_error TEXT,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_sources_project_repo ON sources (project_id, repo_id);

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
    project_id TEXT NOT NULL DEFAULT 'default',
    repo_id TEXT NOT NULL DEFAULT '',
    trust_level TEXT NOT NULL DEFAULT 'external_evidence'
        CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence')),
    external_key TEXT NOT NULL,
    zone TEXT NOT NULL CHECK (zone IN ('confirmed', 'team', 'private')),
    exposure TEXT NOT NULL DEFAULT 'active' CHECK (exposure IN ('active', 'revoked')),
    viking_uri TEXT NOT NULL,
    current_version_id TEXT,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT materials_source_id_external_key_key UNIQUE NULLS NOT DISTINCT (source_id, external_key)
);

CREATE INDEX idx_materials_project_repo ON materials (project_id, repo_id);
CREATE INDEX idx_materials_project_trust ON materials (project_id, trust_level);

CREATE TABLE material_versions (
    id TEXT PRIMARY KEY,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    title TEXT NOT NULL,
    search_body TEXT NOT NULL DEFAULT '',
    abstract_l0 TEXT,
    overview_l1 TEXT,
    tier_synced_at TIMESTAMPTZ,
    provenance_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_version TEXT NOT NULL DEFAULT '',
    toc_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('russian', COALESCE(title, '')), 'A') ||
        setweight(to_tsvector('russian', COALESCE(search_body, '')), 'B')
    ) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE materials
    ADD CONSTRAINT fk_materials_current_version
        FOREIGN KEY (current_version_id) REFERENCES material_versions(id)
        ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE specs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT 'default',
    repo_id TEXT NOT NULL DEFAULT '',
    repo_name TEXT NOT NULL DEFAULT '',
    trust_level TEXT NOT NULL DEFAULT 'canonical' CHECK (trust_level IN ('canonical', 'task_evidence', 'external_evidence')),
    spec_kind TEXT NOT NULL DEFAULT 'internal' CHECK (spec_kind IN ('internal', 'contract')),
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    source_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    current_sha256 TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'superseded')),
    approved_sha256 TEXT,
    approved_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    revision BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT specs_repo_slug_key UNIQUE (repo_name, slug)
);

CREATE INDEX idx_specs_repo_name ON specs (repo_name, updated_at DESC);
CREATE INDEX idx_specs_project_repo ON specs (project_id, repo_id);
CREATE INDEX idx_specs_project_trust ON specs (project_id, trust_level);

CREATE TABLE spec_revisions (
    id TEXT PRIMARY KEY,
    spec_id TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL CHECK (revision >= 1),
    status TEXT NOT NULL CHECK (status IN ('draft', 'approved', 'superseded')),
    content_sha256 TEXT NOT NULL DEFAULT '',
    material_version_id TEXT NULL REFERENCES material_versions(id) ON DELETE SET NULL,
    body_markdown TEXT NOT NULL DEFAULT '',
    approved_at TIMESTAMPTZ NULL,
    approved_by TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_spec_revisions_spec_revision UNIQUE (spec_id, revision)
);

CREATE INDEX idx_spec_revisions_spec_rev ON spec_revisions (spec_id, revision DESC);

CREATE TABLE proposals (
    id TEXT PRIMARY KEY,
    repo_name TEXT NOT NULL DEFAULT '',
    spec_id TEXT REFERENCES specs(id) ON DELETE SET NULL,
    author_actor_id TEXT NOT NULL REFERENCES actors(id),
    author_kind TEXT NOT NULL DEFAULT 'human' CHECK (author_kind IN ('human', 'agent', 'system')),
    author_agent TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('decision', 'note', 'spec_delta')),
    title TEXT NOT NULL,
    blob_sha256 TEXT NOT NULL REFERENCES blobs(sha256),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'publishing', 'approved', 'rejected')),
    reviewed_by TEXT REFERENCES actors(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    published_material_id TEXT REFERENCES materials(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    task_uuid UUID,
    rejection_reason TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_proposals_repo_name ON proposals (repo_name, created_at DESC);
CREATE INDEX idx_proposals_status_created ON proposals (status, created_at DESC);
CREATE INDEX idx_proposals_repo_status_created ON proposals (repo_name, status, created_at DESC);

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
    task_id UUID,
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
    transition_key TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_events_transition_key
    ON events (transition_key)
    WHERE transition_key IS NOT NULL;
CREATE INDEX idx_events_spec_id
    ON events (spec_id)
    WHERE spec_id <> '';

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
    audience TEXT NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted')),
    reason TEXT NOT NULL DEFAULT '',
    file_path TEXT NOT NULL DEFAULT '',
    file_sha256 TEXT NOT NULL DEFAULT '',
    command_sha256 TEXT NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0,
    producer_id TEXT NOT NULL DEFAULT '',
    event_id TEXT NOT NULL DEFAULT '',
    payload_hash TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_audit_events_session
    ON audit_events (session_id, occurred_at DESC);
CREATE UNIQUE INDEX idx_audit_events_producer_event
    ON audit_events (producer_id, event_id)
    WHERE producer_id <> '' AND event_id <> '';
CREATE INDEX idx_audit_events_occurred
    ON audit_events (occurred_at DESC, id DESC);

CREATE TABLE task_material_pins (
    task_id UUID NOT NULL,
    material_id TEXT NOT NULL REFERENCES materials(id),
    version_id TEXT NOT NULL REFERENCES material_versions(id),
    PRIMARY KEY (task_id, material_id)
);

CREATE SEQUENCE task_ticket_seq START 1;

CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    project_key TEXT NOT NULL DEFAULT '',
    ticket_key TEXT NOT NULL DEFAULT '',
    change_slug TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'in_review', 'done', 'archived')),
    phase TEXT NOT NULL DEFAULT 'spec' CHECK (phase IN ('spec', 'implement', 'review')),
    assignee_actor_id TEXT REFERENCES actors(id),
    created_by TEXT NOT NULL REFERENCES actors(id),
    spec_id TEXT REFERENCES specs(id),
    source_proposal_id TEXT REFERENCES proposals(id) ON DELETE SET NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tasks_status_updated ON tasks (status, updated_at DESC);
CREATE INDEX idx_tasks_assignee ON tasks (assignee_actor_id) WHERE assignee_actor_id IS NOT NULL;
CREATE INDEX idx_tasks_spec ON tasks (spec_id) WHERE spec_id IS NOT NULL;
CREATE INDEX idx_tasks_ticket_lower ON tasks (LOWER(ticket_key)) WHERE ticket_key <> '';
CREATE INDEX idx_tasks_change_slug ON tasks (change_slug) WHERE change_slug <> '';
CREATE UNIQUE INDEX uq_tasks_project_ticket_key ON tasks (LOWER(project_key), LOWER(ticket_key)) WHERE ticket_key <> '';
CREATE UNIQUE INDEX uq_tasks_source_proposal_id ON tasks (source_proposal_id) WHERE source_proposal_id IS NOT NULL;
ALTER TABLE admissions
    ADD CONSTRAINT fk_admissions_task FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE SET NULL;
CREATE INDEX idx_admissions_task_id ON admissions (task_id) WHERE task_id IS NOT NULL;
ALTER TABLE task_material_pins
    ADD CONSTRAINT fk_task_material_pins_task FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE;
ALTER TABLE proposals
    ADD CONSTRAINT fk_proposals_task_uuid FOREIGN KEY (task_uuid) REFERENCES tasks(id) ON DELETE SET NULL;
CREATE INDEX idx_proposals_task_uuid ON proposals (task_uuid) WHERE task_uuid IS NOT NULL;

CREATE TABLE task_spec_links (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id          UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    spec_id          TEXT        NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    spec_revision    INT         NOT NULL DEFAULT 0,
    spec_sha256      TEXT        NOT NULL DEFAULT '',
    requirement_refs JSONB       NOT NULL DEFAULT '[]'::jsonb,
    scenario_ids     JSONB       NOT NULL DEFAULT '[]'::jsonb,
    link_role        TEXT        NOT NULL DEFAULT 'implements'
                     CHECK (link_role IN ('implements', 'verifies', 'documents', 'refines')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (task_id, spec_id)
);

CREATE INDEX idx_task_spec_links_task_id ON task_spec_links (task_id);
CREATE INDEX idx_task_spec_links_spec_id ON task_spec_links (spec_id);

CREATE TABLE web_sessions (
    id TEXT PRIMARY KEY,
    session_token_hash TEXT NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_web_sessions_expires ON web_sessions (expires_at);
CREATE INDEX idx_web_sessions_actor ON web_sessions (actor_id);

CREATE TABLE task_workflows (
    task_id UUID PRIMARY KEY REFERENCES tasks(id),
    record JSONB NOT NULL
);

CREATE TABLE task_assignments (
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    requirement_ref TEXT NOT NULL,
    assignee_actor_id TEXT NOT NULL DEFAULT '',
    reviewer_actor_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    coverage_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (task_id, requirement_ref)
);

CREATE INDEX idx_task_assignments_assignee
    ON task_assignments (assignee_actor_id, status);
CREATE INDEX idx_task_assignments_reviewer
    ON task_assignments (reviewer_actor_id, status);

CREATE TABLE action_pages (
    id UUID PRIMARY KEY,
    repo_name TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL DEFAULT '',
    task_id UUID NULL REFERENCES tasks(id) ON DELETE SET NULL,
    created_by TEXT NOT NULL REFERENCES actors(id),
    created_by_kind TEXT NOT NULL DEFAULT 'human' CHECK (created_by_kind IN ('human', 'agent', 'system')),
    created_by_agent TEXT NOT NULL DEFAULT '',
    created_by_session TEXT NOT NULL DEFAULT '',
    recipient_actor_id TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    audience TEXT NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted')),
    requirement_ref TEXT NOT NULL DEFAULT '',
    version_ref TEXT NOT NULL DEFAULT '',
    capability TEXT NOT NULL DEFAULT '',
    parent_message_id UUID NULL,
    kind TEXT NOT NULL DEFAULT 'question' CHECK (kind IN ('checkpoint', 'question', 'proposal_approve', 'spec_approve', 'signoff')),
    gate_level TEXT NOT NULL DEFAULT 'L2' CHECK (gate_level IN ('L1', 'L2', 'L3')),
    target_id TEXT NOT NULL DEFAULT '',
    target_sha256 TEXT NOT NULL DEFAULT '',
    target_revision BIGINT NOT NULL DEFAULT 0,
    title TEXT NOT NULL,
    subtitle TEXT NOT NULL DEFAULT '',
    body_markdown TEXT NOT NULL,
    mode TEXT NOT NULL CHECK (mode IN ('single', 'multi', 'confirm')),
    options_json JSONB NOT NULL,
    sources_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    allow_comment BOOLEAN NOT NULL DEFAULT TRUE,
    content_sha256 TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'answered', 'closed')),
    response_json JSONB NULL,
    annotations_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    responded_at TIMESTAMPTZ NULL,
    closed_by TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    close_reason TEXT NOT NULL DEFAULT '',
    closed_at TIMESTAMPTZ NULL,
    search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', COALESCE(title, '')), 'A') ||
        setweight(to_tsvector('simple', COALESCE(subtitle, '')), 'B') ||
        setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'B') ||
        setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'C')
    ) STORED
);

CREATE UNIQUE INDEX idx_action_pages_idempotency
    ON action_pages (created_by, idempotency_key)
    WHERE idempotency_key <> '';
CREATE UNIQUE INDEX idx_action_pages_open_dedup
    ON action_pages (created_by, task_id, recipient_actor_id, version_ref, requirement_ref, mode)
    WHERE status = 'open' AND kind <> 'signoff' AND task_id IS NOT NULL AND recipient_actor_id IS NOT NULL;
CREATE UNIQUE INDEX idx_action_pages_open_target_dedup
    ON action_pages (kind, target_id)
    WHERE status = 'open' AND target_id <> '';
CREATE INDEX idx_action_pages_task_created
    ON action_pages (task_id, created_at DESC)
    WHERE task_id IS NOT NULL;
CREATE INDEX idx_action_pages_status_created
    ON action_pages (status, created_at DESC);
CREATE INDEX idx_action_pages_recipient_status
    ON action_pages (recipient_actor_id, status, created_at DESC)
    WHERE recipient_actor_id IS NOT NULL;
CREATE INDEX idx_action_pages_gate_status
    ON action_pages (gate_level, status, created_at DESC);
CREATE INDEX idx_action_pages_repo_name
    ON action_pages (repo_name, created_at DESC);
CREATE INDEX idx_action_pages_repo_status_created
    ON action_pages (repo_name, status, created_at DESC);
CREATE INDEX idx_action_pages_parent_msg
    ON action_pages (parent_message_id)
    WHERE parent_message_id IS NOT NULL;
CREATE INDEX idx_action_pages_search_vec
    ON action_pages USING GIN (search_vec);

CREATE TABLE task_messages (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    parent_id UUID NULL REFERENCES task_messages(id) ON DELETE SET NULL,
    idempotency_key TEXT NOT NULL DEFAULT '',
    author_actor_id TEXT NOT NULL REFERENCES actors(id),
    author_kind TEXT NOT NULL CHECK (author_kind IN ('human', 'agent', 'system')),
    author_agent TEXT NOT NULL DEFAULT '',
    author_session TEXT NOT NULL DEFAULT '',
    from_address TEXT NOT NULL DEFAULT '',
    to_address TEXT NOT NULL DEFAULT '',
    recipient_kind TEXT NOT NULL DEFAULT '',
    recipient_actor_id TEXT NULL REFERENCES actors(id) ON DELETE SET NULL,
    recipient_session_id TEXT NOT NULL DEFAULT '',
    recipient_worktree_key TEXT NOT NULL DEFAULT '',
    audience TEXT NOT NULL DEFAULT 'team' CHECK (audience IN ('team', 'restricted')),
    kind TEXT NOT NULL CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note', 'status_note', 'consult', 'draft_answer')),
    requirement_ref TEXT NOT NULL DEFAULT '',
    version_ref TEXT NOT NULL DEFAULT '',
    capability TEXT NOT NULL DEFAULT '',
    hop_count INTEGER NOT NULL DEFAULT 0 CHECK (hop_count >= 0 AND hop_count <= 2),
    delegation_root_id UUID NULL REFERENCES task_messages(id) ON DELETE SET NULL,
    decision_id TEXT NOT NULL DEFAULT '',
    body_markdown TEXT NOT NULL,
    content_sha256 TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    search_vec TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', COALESCE(requirement_ref, '')), 'A') ||
        setweight(to_tsvector('simple', COALESCE(body_markdown, '')), 'B')
    ) STORED
);

CREATE UNIQUE INDEX idx_task_messages_idempotency
    ON task_messages (author_actor_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE INDEX idx_task_messages_task_created
    ON task_messages (task_id, created_at ASC, id ASC);
CREATE INDEX idx_task_messages_recipient_created
    ON task_messages (recipient_actor_id, created_at DESC)
    WHERE recipient_actor_id IS NOT NULL;
CREATE INDEX idx_task_messages_to_address
    ON task_messages (task_id, to_address, created_at DESC);
CREATE INDEX idx_task_messages_quota
    ON task_messages (author_actor_id, recipient_actor_id, created_at DESC)
    WHERE author_kind = 'agent';
CREATE INDEX idx_task_messages_delegation_root
    ON task_messages (delegation_root_id, created_at ASC)
    WHERE delegation_root_id IS NOT NULL;
CREATE INDEX idx_task_messages_recipient_session
    ON task_messages (recipient_session_id, created_at DESC)
    WHERE recipient_session_id <> '';
CREATE INDEX idx_task_messages_search_vec
    ON task_messages USING GIN (search_vec);

ALTER TABLE action_pages
    ADD CONSTRAINT fk_action_pages_parent_message FOREIGN KEY (parent_message_id) REFERENCES task_messages(id) ON DELETE SET NULL;

CREATE TABLE capability_maintainers (
    repo_name TEXT NOT NULL DEFAULT '',
    capability TEXT NOT NULL,
    reviewer_actor_id TEXT NOT NULL REFERENCES actors(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (repo_name, capability)
);

CREATE TABLE uri_ownership (
    viking_uri TEXT PRIMARY KEY,
    source_id TEXT NOT NULL,
    external_key TEXT NOT NULL,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    desired_generation BIGINT NOT NULL DEFAULT 1,
    confirmed_generation BIGINT NOT NULL DEFAULT 0,
    confirmed_version_id TEXT NOT NULL DEFAULT '',
    confirmed_sha256 TEXT NOT NULL DEFAULT '',
    publication_status TEXT NOT NULL DEFAULT 'pending' CHECK (publication_status IN ('pending', 'confirmed', 'superseded', 'degraded', 'pending_delete', 'deleted')),
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE publication_intents (
    id TEXT PRIMARY KEY,
    transition_key TEXT NOT NULL UNIQUE,
    viking_uri TEXT NOT NULL REFERENCES uri_ownership(viking_uri) ON DELETE CASCADE,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    material_version_id TEXT NULL REFERENCES material_versions(id) ON DELETE SET NULL,
    blob_sha256 TEXT NULL REFERENCES blobs(sha256),
    generation BIGINT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'superseded', 'degraded', 'pending_delete', 'deleted')),
    attempts INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_publication_intents_status ON publication_intents (status, updated_at ASC);
CREATE INDEX idx_publication_intents_uri_gen ON publication_intents (viking_uri, generation DESC);

CREATE TABLE uri_ownership_conflicts (
    id BIGSERIAL PRIMARY KEY,
    viking_uri TEXT NOT NULL,
    owner_source_id TEXT NOT NULL,
    owner_external_key TEXT NOT NULL,
    claimant_source_id TEXT NOT NULL,
    claimant_external_key TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_uri_ownership_conflicts_uri ON uri_ownership_conflicts (viking_uri, created_at DESC);

CREATE TABLE audit_producers (
    producer_id TEXT PRIMARY KEY,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE stream_state (
    id INT PRIMARY KEY CHECK (id = 1),
    epoch TEXT NOT NULL,
    retention_boundary BIGINT NOT NULL DEFAULT 0,
    high_watermark BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE recovery_snapshots (
    snapshot_id TEXT PRIMARY KEY,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    scope TEXT NOT NULL,
    epoch TEXT NOT NULL,
    cursor BIGINT NOT NULL,
    boundary BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE recovery_snapshot_items (
    snapshot_id TEXT NOT NULL REFERENCES recovery_snapshots(snapshot_id) ON DELETE CASCADE,
    seq INT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('context', 'spec')),
    uri TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('present', 'deleted')),
    value_json JSONB,
    PRIMARY KEY (snapshot_id, seq),
    UNIQUE (snapshot_id, kind, uri)
);

CREATE TABLE recovery_leases (
    snapshot_id TEXT PRIMARY KEY REFERENCES recovery_snapshots(snapshot_id) ON DELETE CASCADE,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    scope TEXT NOT NULL,
    lease_token_hash TEXT NOT NULL,
    page_secret_hash TEXT NOT NULL,
    cursor BIGINT NOT NULL,
    epoch TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    max_expires_at TIMESTAMPTZ NOT NULL,
    released BOOLEAN NOT NULL DEFAULT FALSE,
    handoff_pinned BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_recovery_leases_active ON recovery_leases (released, expires_at);

CREATE TABLE agent_sessions (
    id TEXT PRIMARY KEY,
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    agent_kind TEXT NOT NULL DEFAULT '',
    repo_name TEXT NOT NULL DEFAULT '',
    worktree_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'idle', 'ended')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at TIMESTAMPTZ NULL
);

CREATE INDEX idx_agent_sessions_actor ON agent_sessions (actor_id, last_seen_at DESC);
CREATE INDEX idx_agent_sessions_status ON agent_sessions (status, last_seen_at DESC);

CREATE TABLE agent_leases (
    worktree_key TEXT PRIMARY KEY,
    task_id UUID NULL REFERENCES tasks(id) ON DELETE SET NULL,
    repo_name TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    agent_kind TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
    phase TEXT NOT NULL DEFAULT 'spec' CHECK (phase IN ('spec', 'implement', 'review')),
    state TEXT NOT NULL DEFAULT 'working' CHECK (state IN ('working', 'waiting_human', 'idle', 'released')),
    waiting_page_id UUID NULL REFERENCES action_pages(id) ON DELETE SET NULL,
    conflict_summary TEXT NOT NULL DEFAULT '',
    activity_summary TEXT NOT NULL DEFAULT '',
    task_progress TEXT NOT NULL DEFAULT '',
    heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_agent_leases_active ON agent_leases (state, expires_at DESC);
CREATE INDEX idx_agent_leases_task ON agent_leases (task_id) WHERE task_id IS NOT NULL;
CREATE INDEX idx_agent_leases_actor ON agent_leases (actor_id, updated_at DESC);

CREATE TABLE task_handoffs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id            UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    from_actor_id      TEXT NOT NULL REFERENCES actors(id),
    from_executor_kind TEXT NOT NULL DEFAULT 'human' CHECK (from_executor_kind IN ('human', 'agent')),
    from_agent_kind    TEXT NOT NULL DEFAULT '',
    from_session_id    TEXT NOT NULL DEFAULT '',
    to_actor_id        TEXT NOT NULL REFERENCES actors(id),
    capability         TEXT NOT NULL DEFAULT '',
    worktree_key       TEXT NOT NULL DEFAULT '',
    transfer_lease     BOOLEAN NOT NULL DEFAULT FALSE,
    status             TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'completed', 'declined')),
    summary            TEXT NOT NULL,
    context_refs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    resolution_note    TEXT NOT NULL DEFAULT '',
    accepted_by        TEXT NULL REFERENCES actors(id),
    accepted_at        TIMESTAMPTZ NULL,
    resolved_by        TEXT NULL REFERENCES actors(id),
    resolved_at        TIMESTAMPTZ NULL,
    message_id         UUID NULL REFERENCES task_messages(id) ON DELETE SET NULL,
    idempotency_key    TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_task_handoffs_task_status ON task_handoffs (task_id, status, created_at DESC);
CREATE INDEX idx_task_handoffs_to_status ON task_handoffs (to_actor_id, status, created_at DESC);
CREATE UNIQUE INDEX idx_task_handoffs_idempotency ON task_handoffs (task_id, from_actor_id, idempotency_key) WHERE idempotency_key <> '';

CREATE TABLE repositories (
    repo_id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT 'default' CHECK (project_id <> ''),
    repo_slug TEXT NOT NULL CHECK (repo_slug <> ''),
    display_name TEXT NOT NULL DEFAULT '',
    default_branch TEXT NOT NULL DEFAULT 'main',
    kind TEXT NOT NULL DEFAULT 'service',
    stack TEXT NOT NULL DEFAULT 'go',
    remote_urls JSONB NOT NULL DEFAULT '[]'::jsonb,
    architecture_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    architecture_sha256 TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_repositories_project_id ON repositories (project_id);
CREATE UNIQUE INDEX uq_repositories_project_slug ON repositories (project_id, repo_slug);

CREATE TABLE repo_dependencies (
    consumer_repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    provider_repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    contract_slug TEXT NOT NULL,
    pinned_sha256 TEXT NOT NULL DEFAULT '',
    drifted BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (consumer_repo_id, provider_repo_id, contract_slug)
);

CREATE INDEX idx_repo_dependencies_provider ON repo_dependencies (provider_repo_id, contract_slug);

CREATE TABLE task_repositories (
    task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'affected' CHECK (role IN ('primary', 'affected', 'provider', 'consumer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (task_id, repo_id)
);

CREATE INDEX idx_task_repositories_repo ON task_repositories (repo_id);
CREATE UNIQUE INDEX idx_task_repositories_primary ON task_repositories (task_id) WHERE role = 'primary';

CREATE TABLE task_subscriptions (
    task_id            UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    subscriber_address TEXT        NOT NULL,
    subscriber_kind    TEXT        NOT NULL CHECK (subscriber_kind IN ('human', 'agent')),
    actor_id           TEXT        NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    session_id         TEXT        NOT NULL DEFAULT '',
    worktree_key       TEXT        NOT NULL DEFAULT '',
    source             TEXT        NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'manual', 'acl_backfill')),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, subscriber_address)
);

CREATE INDEX idx_task_subscriptions_actor ON task_subscriptions (actor_id, task_id);
CREATE INDEX idx_task_subscriptions_addr ON task_subscriptions (subscriber_address);

CREATE TABLE adrs (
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
    valid_from         TIMESTAMPTZ,
    valid_until        TIMESTAMPTZ,
    superseded_by      UUID REFERENCES adrs(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT adrs_project_repo_source_unique UNIQUE (project_id, repo_name, source_path)
);

CREATE INDEX idx_adrs_project_status ON adrs (project_id, status);
CREATE INDEX idx_adrs_project_scope ON adrs (project_id, scope);
CREATE INDEX idx_adrs_project_repo ON adrs (project_id, repo_name);
CREATE INDEX idx_adrs_project_ticket ON adrs (project_id, ticket_key) WHERE ticket_key IS NOT NULL;
CREATE INDEX idx_adrs_affects_c4_gin ON adrs USING GIN (affects_c4);
CREATE INDEX idx_adrs_valid_window ON adrs (project_id, valid_from, valid_until);
CREATE INDEX idx_adrs_superseded_by ON adrs (superseded_by) WHERE superseded_by IS NOT NULL;

CREATE TABLE adr_links (
    from_adr_id UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    to_adr_id   UUID NOT NULL REFERENCES adrs(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('supersedes', 'parent', 'relates_to')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (from_adr_id, to_adr_id, kind),
    CHECK (from_adr_id <> to_adr_id)
);

CREATE INDEX idx_adr_links_to ON adr_links (to_adr_id, kind);
