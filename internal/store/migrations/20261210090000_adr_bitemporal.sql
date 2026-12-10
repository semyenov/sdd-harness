-- +goose Up
ALTER TABLE adrs
    ADD COLUMN IF NOT EXISTS valid_from TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS valid_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS superseded_by UUID REFERENCES adrs(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_adrs_valid_window
    ON adrs (project_id, valid_from, valid_until);

CREATE INDEX IF NOT EXISTS idx_adrs_superseded_by
    ON adrs (superseded_by)
    WHERE superseded_by IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_adrs_superseded_by;
DROP INDEX IF EXISTS idx_adrs_valid_window;

ALTER TABLE adrs
    DROP COLUMN IF EXISTS superseded_by,
    DROP COLUMN IF EXISTS valid_until,
    DROP COLUMN IF EXISTS valid_from;
