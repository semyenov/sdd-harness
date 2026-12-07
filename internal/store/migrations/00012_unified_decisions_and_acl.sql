-- +goose Up
ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'question'
        CHECK (kind IN ('checkpoint', 'question', 'proposal_approve', 'spec_approve', 'signoff')),
    ADD COLUMN IF NOT EXISTS target_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_sha256 TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_revision BIGINT NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX IF NOT EXISTS idx_action_pages_open_target_dedup
    ON action_pages (kind, target_id)
    WHERE status = 'open' AND target_id <> '';

-- +goose Down
DROP INDEX IF EXISTS idx_action_pages_open_target_dedup;
ALTER TABLE action_pages
    DROP COLUMN IF EXISTS target_revision,
    DROP COLUMN IF EXISTS target_sha256,
    DROP COLUMN IF EXISTS target_id,
    DROP COLUMN IF EXISTS kind;
