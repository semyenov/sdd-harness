# Tasks: cli-consolidate-specs-audit

- [x] Создать OpenSpec-изменение `openspec/changes/cli-consolidate-specs-audit/` (`proposal.md`, `design.md`, `tasks.md`, `specs/openspec-governance/spec.md`)
- [x] Реализовать `AuditSpecs(root string) (*SpecAuditReport, error)` и форматирование отчета в `internal/openspec/spec_audit.go`
- [x] Добавить подкоманду `ctx agent spec audit [--dir .] [--json] [--strict]` в `cmd/ctx/agent_spec_cmd.go` и `cmd/ctx/agent_cmd.go`
- [x] Написать unit-тесты в `internal/openspec/spec_audit_test.go` и `cmd/ctx/agent_spec_cmd_test.go`
- [x] Проверить `go vet ./internal/openspec/... ./cmd/ctx/...`, `GIT_CONFIG_GLOBAL=/dev/null go test -race ./internal/openspec/... ./cmd/ctx/...` и `ctx agent spec validate`
