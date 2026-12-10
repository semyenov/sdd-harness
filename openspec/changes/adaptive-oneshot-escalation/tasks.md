# Tasks: Авто-эскалация One-Shot -> OpenSpec

- [x] Создать OpenSpec-изменение `openspec/changes/adaptive-oneshot-escalation/` (`proposal.md`, `design.md`, `tasks.md`, `specs/oneshot-escalation/spec.md`).
- [x] Реализовать `CheckOneShotEscalation` и `OneShotEscalationResult` в `internal/harness/oneshot_escalation.go`.
- [x] Добавить unit-тесты в `internal/harness/oneshot_escalation_test.go`, покрывающие все сценарии спецификации и граничные случаи.
- [x] Прогнать `go test -race ./internal/harness/...`, `go run ./cmd/ctx agent spec validate`, `go run ./cmd/ctx agent arch check --dir .`.
