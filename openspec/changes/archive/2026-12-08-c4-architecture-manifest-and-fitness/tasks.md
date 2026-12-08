# Tasks: c4-architecture-manifest-and-fitness

- [x] 1. Реализовать `internal/openspec/architecture.go` (схема C1/C2/C3, `NormalizeRemoteURL`, валидация, `CanonicalArchitectureSHA256`, генератор базового манифеста) и `internal/openspec/arch_fitness.go` (прямые `allowed_imports`, транзитивный `stdlib_only`, fail-closed `uncovered`/`overlap`, честный `skipped_non_go`)
- [x] 2. Добавить `openspec/architecture.yaml` для `sdd-harness`, CLI-команды `ctx agent arch init|check` (`cmd/ctx/arch_cmd.go`) и интеграцию в `ctx agent check`
- [x] 3. Добавить тесты `internal/openspec/architecture_test.go`, прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/openspec/...`, `go test ./cmd/ctx/...` и `ctx agent spec validate`
