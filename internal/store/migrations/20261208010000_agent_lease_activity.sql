-- +goose Up
ALTER TABLE agent_leases
    ADD COLUMN IF NOT EXISTS activity_summary TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS task_progress TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agent_leases
    DROP COLUMN IF EXISTS task_progress,
    DROP COLUMN IF EXISTS activity_summary;
