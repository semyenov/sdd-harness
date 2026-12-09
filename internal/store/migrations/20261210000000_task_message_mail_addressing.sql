-- +goose Up
ALTER TABLE task_messages
    ADD COLUMN IF NOT EXISTS from_address TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS to_address TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS recipient_kind TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_task_messages_to_address
    ON task_messages (task_id, to_address, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_task_messages_to_address;

ALTER TABLE task_messages
    DROP COLUMN IF EXISTS recipient_kind,
    DROP COLUMN IF EXISTS to_address,
    DROP COLUMN IF EXISTS from_address;
