# Design: Изоляция `TestWave4MaintainersHandoffAndDraftAnswerCLI` от переменных окружения агента (`fix-preexisting-api-cli-tests`)

## Решение

- В `cmd/ctx/wave4_cli_test.go` в начале `TestWave4MaintainersHandoffAndDraftAnswerCLI` добавить:
  ```go
  t.Setenv("SDD_AGENT_KIND", "")
  t.Setenv("SDD_SESSION_ID", "")
  ```
- Это совпадает с паттерном в `cmd/ctx/identity_cli_test.go:68-69`:
  - шаг 1 (`ctx maintainers set`) проверяет отсутствие `X-Executor-Kind: agent` для человеческого вызова;
  - шаг 2 (`ctx agent maintainers resolve`) по-прежнему отправляет `X-Executor-Kind: agent`, так как `cmd/ctx/main.go:351` выставляет `ExecutorAgent` для всех подкоманд `agent *`.

## Верификация

- `SDD_AGENT_KIND=agy go test -count=1 -race ./cmd/ctx -run TestWave4MaintainersHandoffAndDraftAnswerCLI` проходит.
- `go test -race ./cmd/ctx/...` и `go vet ./...` проходят полностью.
