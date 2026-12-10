# Tasks: C4 Fitness-функции (Agent Legibility) и линтинг AGENTS.md

- [x] Создать OpenSpec-изменение `openspec/changes/c4-fitness-and-agents-lint/` (`proposal.md`, `design.md`, `tasks.md`, `specs/architecture-check/spec.md`).
- [x] Добавить опциональную конфигурацию `FitnessConfig` в `internal/openspec/architecture.go` и ее валидацию.
- [x] Реализовать `internal/openspec/fitness_check.go` (Agent Legibility AST-счетчик строк, `AGENTS.md` diet lint, настраиваемый режим no-orphan packages) и интегрировать в `CheckArchitecture`.
- [x] Добавить unit-тесты на все 3 проверки в `internal/openspec/fitness_check_test.go`.
- [x] Прогнать `go test -race ./internal/openspec/...` и `go run ./cmd/ctx agent arch check --dir .`.
