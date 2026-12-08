---
wave: 2
depends_on: []
owned_paths:
  - internal/harness/
---

# Proposal: Устранение гонки данных при конкурентном доступе к `SessionBinding` (`fix-harness-session-race`)

## Why

При запуске `go test -race ./internal/harness/...` воспроизводится гонка данных в `TestConcurrentMutatingPreToolAutoClaimNoRace`: `Engine.resolveSession` обновляет общий `*SessionBinding` через `refreshSessionFromDisk(s)` под `e.mu.Lock()`, но возвращает сам разделяемый указатель `s` наружу. Пока первый обработчик `Handle` читает `sess.Phase` / `sess.SpecSlug` в `handlePreTool`, второй конкурентный вызов `Handle` перезаписывает поля того же `*SessionBinding` в `refreshSessionFromDisk`.

## What Changes

1. В `internal/harness/engine_sessions.go` изменить `resolveSession` так, чтобы после обновления кешированной записи под `e.mu.Lock()` возвращалась безопасная копия (`cloneSessionBinding(s)`), а любые мутации кешированной сессии (например `StopRetries`, `SpecDrifted`) синхронизировались через явные мьютекс-методы на `Engine`.
2. Убедиться, что `go test -race -count=3 ./internal/harness/...` стабильно проходит без предупреждений детектора гонок.

## Boundaries & Constraints

- **Always:** строго сохранить поведение `Handle`, `StopRetries`, `SpecDrifted`, `SessionStart`/`BeforeTurn`/`PreTool`/`PostTool`/`Stop` и авто-claim worktree lease; `go test -race -count=3 ./internal/harness/...` обязан проходить без единого race warning.
- **Ask First:** изменение структуры `SessionBinding` или формата `.ctx/session.json`.
- **Never:** не ослаблять или не отключать `TestConcurrentMutatingPreToolAutoClaimNoRace`.

## Non-Goals

- Изменение политик CEL или протокола `hookwire`.
