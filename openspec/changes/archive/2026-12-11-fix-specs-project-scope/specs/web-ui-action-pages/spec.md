# Capability: web-ui-action-pages (delta)

## MODIFIED Requirements

### Requirement: Project-scoped specification listing on /specs

`/specs` MUST resolve `project:<ns>` scopes from `ctx_repo` / `?repo=` to all repositories belonging to project `<ns>` instead of querying `ListSpecsByRepo` with the literal `project:<ns>` string.

#### Scenario: Selecting project:semyenov shows sdd-harness specs

- **GIVEN** specifications exist with `repo_name = "semyenov/sdd-harness"` and repository `semyenov/sdd-harness` has `project_id = "semyenov"`
- **WHEN** a user requests `/specs` with active scope `project:semyenov`
- **THEN** `/specs` returns all specifications belonging to `semyenov/sdd-harness`
- **AND** excludes specifications from other projects (e.g. `riskint/*`)
