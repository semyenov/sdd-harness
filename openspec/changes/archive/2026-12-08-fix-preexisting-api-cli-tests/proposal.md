# Proposal: Изоляция `TestWave4MaintainersHandoffAndDraftAnswerCLI` от переменных окружения агента (`fix-preexisting-api-cli-tests`)

## Why

При запуске `go test ./...` или `ctx agent check` из сессии агента (`agy`, `codex`, `pi-go`), где в окружении выставлена переменная `SDD_AGENT_KIND`, тест `TestWave4MaintainersHandoffAndDraftAnswerCLI` в `cmd/ctx/wave4_cli_test.go` стабильно падает на проверке человеческого вызова `ctx maintainers set`: `cmd/ctx/main.go` намеренно помечает вызов заголовком `X-Executor-Kind: agent` при непустом `SDD_AGENT_KIND`, а тест не очищает `SDD_AGENT_KIND` / `SDD_SESSION_ID` через `t.Setenv`, как это сделано в `cmd/ctx/identity_cli_test.go`. (Тест `/s/same-h1` в `internal/api` уже исправлен на `main` в коммите `c5b53c7`.)

## What Changes

- В `cmd/ctx/wave4_cli_test.go` в начале `TestWave4MaintainersHandoffAndDraftAnswerCLI` добавить `t.Setenv("SDD_AGENT_KIND", "")` и `t.Setenv("SDD_SESSION_ID", "")`, чтобы тест детерминированно проверял human vs agent заголовки независимо от окружения запуска.

## Non-Goals

- Изменение production-логики `cmd/ctx/main.go` по tainting `X-Executor-Kind: agent` при наличии `SDD_AGENT_KIND`.
