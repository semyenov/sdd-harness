# Задачи: allow-all-ctx-agent-commands-without-approval

- [x] Реализовать `isPureCtxAgentCommand` в `internal/harness/policy.go` и освободить чистые `ctx agent ...` от `reMutatingCmd` в `spec`/`review` и от блокировок/маркеров `AuditSpool` в `internal/harness/engine.go`
- [x] Добавить `deploy/docker/configs/codex-sdd-harness.rules`, запись `.codex/rules/sdd-harness.rules` в `internal/ctxclient/chat.go`, установку в `Makefile` (`install-local`) и `deploy/docker/Dockerfile.agent-host`
- [x] Добавить тесты в `internal/harness/harness_test.go` и `internal/ctxclient/ctxclient_test.go`
- [x] Прогнать `make check` + `go test -race -count=1 ./cmd/harness-hook/...`, проверить правила Codex, установить локально и обновить Docker
