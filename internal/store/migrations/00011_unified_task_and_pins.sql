-- +goose Up
ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS change_slug text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_tasks_change_slug
    ON tasks (change_slug)
    WHERE change_slug <> '';

DELETE FROM task_material_pins
WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_material_pins.task_id);

ALTER TABLE task_material_pins
    DROP CONSTRAINT IF EXISTS fk_task_material_pins_task;

ALTER TABLE task_material_pins
    ADD CONSTRAINT fk_task_material_pins_task
        FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE;

UPDATE proposals
SET task_uuid = NULL
WHERE task_uuid IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = proposals.task_uuid);

ALTER TABLE proposals
    DROP CONSTRAINT IF EXISTS fk_proposals_task_uuid;

ALTER TABLE proposals
    ADD CONSTRAINT fk_proposals_task_uuid
        FOREIGN KEY (task_uuid) REFERENCES tasks(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_proposals_task_uuid
    ON proposals (task_uuid)
    WHERE task_uuid IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_proposals_task_uuid;

ALTER TABLE proposals
    DROP CONSTRAINT IF EXISTS fk_proposals_task_uuid;

ALTER TABLE task_material_pins
    DROP CONSTRAINT IF EXISTS fk_task_material_pins_task;

DROP INDEX IF EXISTS idx_tasks_change_slug;

ALTER TABLE tasks
    DROP COLUMN IF EXISTS change_slug;
