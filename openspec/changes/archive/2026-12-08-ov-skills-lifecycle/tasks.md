# Tasks: ov-skills-lifecycle

- [x] 1. Реализовать `SkillManager`, `ValidateSkillName` и методы `ListSkills`/`FindSkills`/`GetSkill`/`ValidateSkill`/`UpdateSkill`/`DeleteSkill` в `internal/openviking/skills.go` с unit-тестами в `internal/openviking/skills_test.go`
- [x] 2. Реализовать Huma v2 маршруты `/api/v1/openviking/skills*` в `internal/api/openviking_skills.go` (подключение в `internal/api/openviking_ops.go`) с fail-closed сканированием секретов, `requireAdminHumanActor`, `audit_events` и тестами в `internal/api/openviking_skills_test.go`
- [x] 3. Добавить методы клиента в `internal/ctxclient/openviking_skills.go` и CLI-команды `ctx agent ov skills` (read-only) и `ctx ov skills` в `cmd/ctx/ov_skills_cmd.go` (`cmd/ctx/ov_cmd.go`)
- [x] 4. Выполнить `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/... ./internal/api/... ./cmd/ctx/...` и `ctx agent spec validate`
