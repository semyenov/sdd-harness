# Capability: acceptance-gate

Mechanical server-side gate requiring an approved acceptance checkpoint (`action_page` with status `answered`) before transitioning a task to `done`, with an admin-only `force` override.

## ADDED Requirements

### Requirement: Block transition to done without an approved acceptance checkpoint

When `PATCH /api/v1/tasks/{id}` requests `status: "done"` on a task whose current status is not `done`, and the request is not an admin `force: true` override, the server MUST check for at least one `action_page` linked to the task with status `answered`. If none exists, the server MUST reject the request with `409 Conflict`.

#### Scenario: Transition to done without approved checkpoint returns 409 Conflict
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** a member calls `PATCH /api/v1/tasks/{id}` with `status: "done"`
- **THEN** the server responds with `409 Conflict` and a Russian error message instructing to publish `checkpoint --stage review` and wait for approval

#### Scenario: Transition to done with approved checkpoint succeeds with 200 OK
- **GIVEN** an existing task in status `in_review` with an answered `action_page` linked to that task
- **WHEN** a member calls `PATCH /api/v1/tasks/{id}` with `status: "done"`
- **THEN** the server responds with `200 OK` and updates the task status to `done`

### Requirement: Admin-only force override for transitioning to done

`PATCH /api/v1/tasks/{id}` MUST accept an optional `force: true` field that bypasses the acceptance checkpoint gate ONLY when the authenticated actor has role `admin`.

#### Scenario: Admin with force=true bypasses checkpoint gate
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** an `admin` actor calls `PATCH /api/v1/tasks/{id}` with `status: "done"` and `force: true`
- **THEN** the server responds with `200 OK` and updates the task status to `done`

#### Scenario: Non-admin with force=true is rejected with 409 Conflict
- **GIVEN** an existing task in status `in_review` with no answered `action_page`
- **WHEN** a non-admin (`member`) actor calls `PATCH /api/v1/tasks/{id}` with `status: "done"` and `force: true`
- **THEN** the server responds with `409 Conflict`

### Requirement: CLI ctx agent close supports --force flag

`ctx agent close` MUST support a `--force` boolean flag that includes `force: true` in the `PATCH /api/v1/tasks/{id}` payload.

#### Scenario: ctx agent close --force sends force=true in PATCH body
- **GIVEN** a git repository with a commit and a CTX Hub task
- **WHEN** `ctx agent close --task <id> --summary "Done" --force` is executed
- **THEN** the CLI sends `PATCH /api/v1/tasks/{id}` with `force: true` in the JSON payload
