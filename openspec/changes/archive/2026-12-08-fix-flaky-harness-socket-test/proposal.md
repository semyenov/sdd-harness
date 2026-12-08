---
wave: 4
depends_on: []
owned_paths:
  - internal/ctxclient/
---

# Proposal: Стабилизация `TestBuildAgentCommandRestartsStaleHarnessSocket` под нагрузкой (`fix-flaky-harness-socket-test`)

## Why

При полном параллельном прогоне `go test ./...` периодически падает `TestBuildAgentCommandRestartsStaleHarnessSocket` в `internal/ctxclient/ctxclient_test.go:796` с таймаутом `harnessd socket ... did not become reachable`: тестовый helper-процесс `TestHelperHarnessSocketListener` живет всего 2 секунды, а запуск дочернего Go test-бинаря под высокой CPU-нагрузкой может занять >1-2s, из-за чего сокет либо не успевает подняться за 3s, либо закрывается до проверки.

## What Changes

1. В `internal/ctxclient/ctxclient_test.go` увеличить время жизни `TestHelperHarnessSocketListener` с 2s до 15s и корректно завершать процесс по `t.Cleanup` (или по закрытию управляющего файла), чтобы тест никогда не зависел от тайминга CPU.
2. При необходимости слегка увеличить таймаут ожидания поднятия сокета в `internal/ctxclient/chat.go` (`ensureHarnessDaemon`) с 3s до 5s для надежного автостарта под нагрузкой.

## Boundaries & Constraints

- **Always:** сохранить все проверки перезапуска устаревшего сокета и достижимости нового сокета; `go test -race -count=5 -run TestBuildAgentCommandRestartsStaleHarnessSocket ./internal/ctxclient/...` и полный `go test ./internal/ctxclient/...` обязаны проходить стабильно.
- **Ask First:** изменение протокола `harnessd` или пути сокета.
- **Never:** не пропускать (`t.Skip`) и не ослаблять проверки теста.

## Non-Goals

- Изменение самого демона `harnessd`.
