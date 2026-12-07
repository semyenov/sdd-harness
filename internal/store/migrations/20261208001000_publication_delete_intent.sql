-- +goose Up
ALTER TABLE uri_ownership
    DROP CONSTRAINT IF EXISTS uri_ownership_publication_status_check;
ALTER TABLE uri_ownership
    ADD CONSTRAINT uri_ownership_publication_status_check
    CHECK (publication_status IN ('pending', 'confirmed', 'superseded', 'degraded', 'pending_delete', 'deleted'));

ALTER TABLE publication_intents
    DROP CONSTRAINT IF EXISTS publication_intents_status_check;
ALTER TABLE publication_intents
    ADD CONSTRAINT publication_intents_status_check
    CHECK (status IN ('pending', 'confirmed', 'superseded', 'degraded', 'pending_delete', 'deleted'));

-- +goose Down
UPDATE publication_intents
SET status = 'superseded'
WHERE status IN ('pending_delete', 'deleted');

UPDATE uri_ownership
SET publication_status = 'superseded'
WHERE publication_status IN ('pending_delete', 'deleted');

ALTER TABLE publication_intents
    DROP CONSTRAINT IF EXISTS publication_intents_status_check;
ALTER TABLE publication_intents
    ADD CONSTRAINT publication_intents_status_check
    CHECK (status IN ('pending', 'confirmed', 'superseded', 'degraded'));

ALTER TABLE uri_ownership
    DROP CONSTRAINT IF EXISTS uri_ownership_publication_status_check;
ALTER TABLE uri_ownership
    ADD CONSTRAINT uri_ownership_publication_status_check
    CHECK (publication_status IN ('pending', 'confirmed', 'superseded', 'degraded'));
