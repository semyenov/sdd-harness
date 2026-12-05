-- +goose Up
CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    ticket_key TEXT NOT NULL DEFAULT '',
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

CREATE INDEX idx_tasks_status_updated ON tasks (status, updated_at DESC);
CREATE INDEX idx_tasks_assignee ON tasks (assignee_actor_id);
CREATE INDEX idx_tasks_spec ON tasks (spec_id);
CREATE INDEX idx_tasks_ticket_lower ON tasks (lower(ticket_key));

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

-- +goose Down
DROP TABLE IF EXISTS web_sessions;
DROP TABLE IF EXISTS tasks;
