-- +goose Up
ALTER TABLE proposals ADD COLUMN task_uuid UUID, ADD COLUMN rejection_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE proposals DROP CONSTRAINT proposals_status_check;
ALTER TABLE proposals ADD CHECK (status IN ('pending','publishing','approved','rejected'));
-- +goose Down
UPDATE proposals SET status='pending' WHERE status='publishing';
ALTER TABLE proposals DROP CONSTRAINT proposals_status_check;
ALTER TABLE proposals ADD CHECK (status IN ('pending','approved','rejected'));
ALTER TABLE proposals DROP COLUMN task_uuid, DROP COLUMN rejection_reason;
