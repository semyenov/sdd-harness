-- +goose Up
CREATE TABLE uri_ownership (
    viking_uri TEXT PRIMARY KEY,
    source_id TEXT NOT NULL,
    external_key TEXT NOT NULL,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    desired_generation BIGINT NOT NULL DEFAULT 1,
    confirmed_generation BIGINT NOT NULL DEFAULT 0,
    confirmed_version_id TEXT NOT NULL DEFAULT '',
    confirmed_sha256 TEXT NOT NULL DEFAULT '',
    publication_status TEXT NOT NULL DEFAULT 'pending' CHECK (publication_status IN ('pending', 'confirmed', 'superseded', 'degraded')),
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE publication_intents (
    id TEXT PRIMARY KEY,
    transition_key TEXT NOT NULL UNIQUE,
    viking_uri TEXT NOT NULL REFERENCES uri_ownership(viking_uri) ON DELETE CASCADE,
    material_id TEXT NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    material_version_id TEXT NOT NULL,
    blob_sha256 TEXT NOT NULL,
    generation BIGINT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'superseded', 'degraded')),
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

ALTER TABLE audit_events
    ADD COLUMN IF NOT EXISTS producer_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS event_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS payload_hash TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_events_producer_event
    ON audit_events (producer_id, event_id)
    WHERE producer_id <> '' AND event_id <> '';

ALTER TABLE events
    ADD COLUMN IF NOT EXISTS transition_key TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_events_transition_key
    ON events (transition_key)
    WHERE transition_key IS NOT NULL;

CREATE TABLE stream_state (
    id INT PRIMARY KEY CHECK (id = 1),
    epoch TEXT NOT NULL,
    retention_boundary BIGINT NOT NULL DEFAULT 0,
    high_watermark BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO stream_state (id, epoch, retention_boundary, high_watermark)
VALUES (1, 'e1', 0, COALESCE((SELECT MAX(seq) FROM events), 0))
ON CONFLICT (id) DO NOTHING;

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

-- +goose Down
DROP TABLE IF EXISTS recovery_leases;
DROP TABLE IF EXISTS recovery_snapshot_items;
DROP TABLE IF EXISTS recovery_snapshots;
DROP TABLE IF EXISTS stream_state;
DROP INDEX IF EXISTS idx_events_transition_key;
ALTER TABLE events DROP COLUMN IF EXISTS transition_key;
DROP INDEX IF EXISTS idx_audit_events_producer_event;
ALTER TABLE audit_events
    DROP COLUMN IF EXISTS payload_hash,
    DROP COLUMN IF EXISTS event_id,
    DROP COLUMN IF EXISTS producer_id;
DROP TABLE IF EXISTS audit_producers;
DROP TABLE IF EXISTS uri_ownership_conflicts;
DROP TABLE IF EXISTS publication_intents;
DROP TABLE IF EXISTS uri_ownership;
