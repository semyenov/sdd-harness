-- +goose Up
CREATE TABLE task_workflows (
 task_id uuid PRIMARY KEY REFERENCES tasks(id),
 record jsonb NOT NULL
);
-- +goose Down
DROP TABLE task_workflows;
