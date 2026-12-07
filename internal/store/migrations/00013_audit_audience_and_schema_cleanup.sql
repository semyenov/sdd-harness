-- +goose Up
ALTER TABLE audit_events
    ADD COLUMN IF NOT EXISTS audience TEXT NOT NULL DEFAULT 'team'
        CHECK (audience IN ('team', 'restricted'));

UPDATE audit_events
SET audience = 'restricted'
WHERE reason LIKE '%audience=restricted%';

CREATE INDEX IF NOT EXISTS idx_audit_events_occurred
    ON audit_events (occurred_at DESC, id DESC);

-- +goose Down
UPDATE audit_events
SET reason = CASE
    WHEN reason = '' THEN 'audience=restricted'
    ELSE reason || ' audience=restricted'
END
WHERE audience = 'restricted'
  AND reason NOT LIKE '%audience=restricted%';

DROP INDEX IF EXISTS idx_audit_events_occurred;
ALTER TABLE audit_events
    DROP COLUMN IF EXISTS audience;
