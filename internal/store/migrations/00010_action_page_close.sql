-- +goose Up
ALTER TABLE action_pages
    DROP CONSTRAINT IF EXISTS action_pages_status_check;

ALTER TABLE action_pages
    ADD CONSTRAINT action_pages_status_check CHECK (status IN ('open', 'answered', 'closed'));

ALTER TABLE action_pages
    ADD COLUMN IF NOT EXISTS closed_by text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS close_reason text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS closed_at timestamptz NULL;

-- +goose Down
ALTER TABLE action_pages
    DROP COLUMN IF EXISTS closed_at,
    DROP COLUMN IF EXISTS close_reason,
    DROP COLUMN IF EXISTS closed_by;

DELETE FROM action_pages WHERE status = 'closed';

ALTER TABLE action_pages
    DROP CONSTRAINT IF EXISTS action_pages_status_check;

ALTER TABLE action_pages
    ADD CONSTRAINT action_pages_status_check CHECK (status IN ('open', 'answered'));
