# Tasks: subagent-live-telemetry (SDD-28)

1. [ ] Добавить `internal/harness/session_guard.go` и интеграцию `RequireSessionLease` в `PolicyEngine.Evaluate` (`internal/harness/policy.go`).
2. [ ] Добавить unit-тесты `internal/harness/session_guard_test.go` (deny write without lease, allow read without lease, allow write with lease).
3. [ ] Добавить CLI-команды `ctx agent lease register` и `ctx agent lease release` в `cmd/ctx/agent_lease.go` + unit-тесты `cmd/ctx/agent_lease_test.go`.
4. [ ] Обновить `.agents/skills/ctx/SKILL.md` (обязательная регистрация lease для субагентов).
5. [ ] Прогнать `go test -race ./internal/harness/... ./cmd/ctx/...`, `ctx agent spec validate`, `ctx agent arch check --dir .`.
6. [ ] Опубликовать `CHECKPOINT 2` на `/pages/{id}` и после приёмки закрыть `SDD-28` через `ctx agent close --change subagent-live-telemetry`.
