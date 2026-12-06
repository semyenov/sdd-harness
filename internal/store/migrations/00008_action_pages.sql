-- +goose Up
CREATE TABLE IF NOT EXISTS action_pages (
    id uuid PRIMARY KEY,
    idempotency_key text NOT NULL DEFAULT '',
    task_id uuid NULL REFERENCES tasks(id) ON DELETE SET NULL,
    created_by text NOT NULL REFERENCES actors(id),
    title text NOT NULL,
    subtitle text NOT NULL DEFAULT '',
    body_markdown text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('single', 'multi', 'confirm')),
    options_json jsonb NOT NULL,
    sources_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    allow_comment boolean NOT NULL DEFAULT true,
    content_sha256 text NOT NULL,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'answered')),
    response_json jsonb NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    responded_at timestamptz NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_action_pages_idempotency
    ON action_pages (created_by, idempotency_key)
    WHERE idempotency_key <> '';

CREATE INDEX IF NOT EXISTS idx_action_pages_task_created
    ON action_pages (task_id, created_at DESC)
    WHERE task_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_action_pages_status_created
    ON action_pages (status, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS action_pages;
