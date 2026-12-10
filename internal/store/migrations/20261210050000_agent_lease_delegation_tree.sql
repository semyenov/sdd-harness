-- +goose Up
ALTER TABLE agent_leases
    ADD COLUMN IF NOT EXISTS parent_worktree_key TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS parent_session_id   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS role                TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_agent_leases_parent_worktree_key
    ON agent_leases (parent_worktree_key)
    WHERE parent_worktree_key <> '';

-- +goose Down
DROP INDEX IF EXISTS idx_agent_leases_parent_worktree_key;

ALTER TABLE agent_leases
    DROP COLUMN IF EXISTS role,
    DROP COLUMN IF EXISTS parent_session_id,
    DROP COLUMN IF EXISTS parent_worktree_key;
