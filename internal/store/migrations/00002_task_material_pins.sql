-- +goose Up
CREATE TABLE task_material_pins (
    task_id UUID NOT NULL,
    material_id TEXT NOT NULL REFERENCES materials(id),
    version_id TEXT NOT NULL REFERENCES material_versions(id),
    PRIMARY KEY (task_id, material_id)
);
-- +goose Down
DROP TABLE task_material_pins;
