-- +goose Up
CREATE TABLE IF NOT EXISTS task_spec_links (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id          UUID        NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    spec_id          TEXT        NOT NULL REFERENCES specs(id) ON DELETE CASCADE,
    spec_revision    INT         NOT NULL DEFAULT 0,
    spec_sha256      TEXT        NOT NULL DEFAULT '',
    requirement_refs JSONB       NOT NULL DEFAULT '[]'::jsonb,
    scenario_ids     JSONB       NOT NULL DEFAULT '[]'::jsonb,
    link_role        TEXT        NOT NULL DEFAULT 'implements'
                     CHECK (link_role IN ('implements', 'verifies', 'documents', 'refines')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (task_id, spec_id)
);

CREATE INDEX IF NOT EXISTS idx_task_spec_links_task_id
    ON task_spec_links (task_id);

CREATE INDEX IF NOT EXISTS idx_task_spec_links_spec_id
    ON task_spec_links (spec_id);

ALTER TABLE admissions
    ADD COLUMN IF NOT EXISTS task_id UUID REFERENCES tasks(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_admissions_task_id
    ON admissions (task_id)
    WHERE task_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_admissions_task_id;
ALTER TABLE admissions
    DROP COLUMN IF EXISTS task_id;
DROP INDEX IF EXISTS idx_task_spec_links_spec_id;
DROP INDEX IF EXISTS idx_task_spec_links_task_id;
DROP TABLE IF EXISTS task_spec_links;
