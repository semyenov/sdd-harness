-- +goose Up
CREATE TABLE project_task_keys (
    project_key text NOT NULL,
    ticket_key text NOT NULL,
    task_id uuid NOT NULL UNIQUE REFERENCES tasks(id),
    PRIMARY KEY (project_key, ticket_key)
);

-- +goose Down
DROP TABLE project_task_keys;
