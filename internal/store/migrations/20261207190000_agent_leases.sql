-- +goose Up
CREATE TABLE IF NOT EXISTS agent_leases (
    worktree_key TEXT PRIMARY KEY,
    task_id UUID NULL REFERENCES tasks(id) ON DELETE SET NULL,
    repo_name TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    actor_id TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    agent_kind TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL,
    phase TEXT NOT NULL DEFAULT 'spec' CHECK (phase IN ('spec', 'implement', 'review')),
    state TEXT NOT NULL DEFAULT 'working' CHECK (state IN ('working', 'waiting_human', 'idle', 'released')),
    waiting_page_id UUID NULL REFERENCES action_pages(id) ON DELETE SET NULL,
    conflict_summary TEXT NOT NULL DEFAULT '',
    heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_leases_active
    ON agent_leases (state, expires_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_leases_task
    ON agent_leases (task_id)
    WHERE task_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_leases_actor
    ON agent_leases (actor_id, updated_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_agent_leases_actor;
DROP INDEX IF EXISTS idx_agent_leases_task;
DROP INDEX IF EXISTS idx_agent_leases_active;
DROP TABLE IF EXISTS agent_leases;
