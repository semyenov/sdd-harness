-- +goose Up
ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS gate_level TEXT NOT NULL DEFAULT 'L2' CHECK (gate_level IN ('L1', 'L2', 'L3'));

ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS annotations_json JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS idx_action_pages_gate_status
    ON action_pages (gate_level, status, created_at DESC);

ALTER TABLE task_messages DROP CONSTRAINT IF EXISTS task_messages_kind_check;
ALTER TABLE task_messages
    ADD CONSTRAINT task_messages_kind_check
    CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note', 'status_note'));

-- +goose Down
DELETE FROM task_messages WHERE kind = 'status_note';
ALTER TABLE task_messages DROP CONSTRAINT IF EXISTS task_messages_kind_check;
ALTER TABLE task_messages
    ADD CONSTRAINT task_messages_kind_check
    CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note'));

DROP INDEX IF EXISTS idx_action_pages_gate_status;
ALTER TABLE action_pages DROP COLUMN IF EXISTS annotations_json;
ALTER TABLE action_pages DROP COLUMN IF EXISTS gate_level;
