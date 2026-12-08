-- +goose Up
ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS recipient_session_id TEXT NOT NULL DEFAULT '';

ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS recipient_worktree_key TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_task_messages_recipient_session
    ON task_messages (recipient_session_id, created_at DESC)
    WHERE recipient_session_id <> '';

-- +goose Down
DROP INDEX IF EXISTS idx_task_messages_recipient_session;
ALTER TABLE task_messages DROP COLUMN IF EXISTS recipient_worktree_key;
ALTER TABLE task_messages DROP COLUMN IF EXISTS recipient_session_id;
