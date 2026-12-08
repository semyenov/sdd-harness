# Design: Полный жизненный цикл скиллов OpenViking

## Architecture

1. **`internal/openviking/skills.go`:**
   - DTO: `SkillSummary` (`Name`, `URI`, `Description`, `Score`), `SkillValidation` (`Valid`, `Errors`).
   - Интерфейс `SkillManager`:
     - `ListSkills(ctx) ([]SkillSummary, error)` -> `sdk.ListSkills(opCtx, &ovsdk.ListSkillsOptions{TargetURI: "viking://agent/skills"})`
     - `FindSkills(ctx, query string, limit int) ([]SkillSummary, error)` -> `sdk.FindSkills`
     - `GetSkill(ctx, name string) (map[string]any, error)` -> `sdk.GetSkill`
     - `ValidateSkill(ctx, markdown string) (*SkillValidation, error)` -> `sdk.ValidateSkill`
     - `UpdateSkill(ctx, name, markdown string) error` -> `sdk.UpdateSkill` с `doWithPathBusyRetry`
     - `DeleteSkill(ctx, name string) error` -> `sdk.DeleteSkill` с `doWithPathBusyRetry` (404 идемпотентно `nil`)
   - `ValidateSkillName(name string) (string, error)`: строго `^[a-zA-Z0-9._-]+$` без `..`.
2. **`internal/api/openviking_skills.go`:**
   - Регистрируется из `registerOpenVikingOpsRoutes` в `internal/api/openviking_ops.go` (не конфликтует с `server.go`).
   - `GET /api/v1/openviking/skills` (`?q=&limit=10`), `GET /api/v1/openviking/skills/{name}`: любой активный аутентифицированный актор.
   - `PUT /api/v1/openviking/skills/{name}`: `requireAdminHumanActor` -> `deps.Scanner.SanitizeForIngestion` (fail-closed `503`/`422`) -> `ValidateSkill` -> `UpdateSkill` под `WithSystemPublisher` -> `audit_events` (`openviking.skill.updated`).
   - `DELETE /api/v1/openviking/skills/{name}`: `requireAdminHumanActor` -> `DeleteSkill` под `WithSystemPublisher` -> `audit_events` (`openviking.skill.deleted`).
3. **`internal/ctxclient/openviking_skills.go`, `cmd/ctx/ov_skills_cmd.go`, `cmd/ctx/ov_cmd.go`:**
   - В `AgentOVCmd`: только `Skills AgentOVSkillsCmd` (read-only list/find).
   - В `OVCmd`: `Skills OVSkillsCmd` (`list`, `get`, `update`, `delete`).

## Code Map

- `internal/openviking/skills.go` & `skills_test.go` — `SkillManager` и unit-тесты.
- `internal/api/openviking_skills.go` & `openviking_skills_test.go` — Huma v2 маршруты, fail-closed scanner, RBAC/executor и аудит тесты.
- `internal/api/openviking_ops.go` — вызов `registerOpenVikingSkillRoutes(api, deps)`.
- `internal/ctxclient/openviking_skills.go` — HTTP-клиент.
- `cmd/ctx/ov_skills_cmd.go` & `cmd/ctx/ov_cmd.go` — CLI-команды `ctx agent ov skills` и `ctx ov skills`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/api/... ./cmd/ctx/... -run "TestSkill|TestOpenVikingSkills|TestOVCLI"`
- `go build ./...`, `go vet ./...`
- `ctx agent spec validate --dir <wt> --change ov-skills-lifecycle`
