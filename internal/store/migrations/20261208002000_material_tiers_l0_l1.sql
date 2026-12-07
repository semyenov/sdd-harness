-- +goose Up
ALTER TABLE material_versions
    ADD COLUMN IF NOT EXISTS abstract_l0 TEXT,
    ADD COLUMN IF NOT EXISTS overview_l1 TEXT,
    ADD COLUMN IF NOT EXISTS tier_synced_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE material_versions
    DROP COLUMN IF EXISTS tier_synced_at,
    DROP COLUMN IF EXISTS overview_l1,
    DROP COLUMN IF EXISTS abstract_l0;
