# Design: Декомпозиция `internal/harness/engine.go`

## Architecture

Перенос существующих функций и типов внутри одного пакета `harness` по 4 тематическим файлам:
- `engine.go`: конфигурация, состояние `Engine`, уведомления и диспетчер `Handle`.
- `engine_guidance.go`: `SessionStart`, `BeforeTurn`, генерация подсказок SDD и чтение задач/спеков.
- `engine_hooks.go`: `PreTool`, `PostTool`, `Stop` и безопасное форматирование активности.
- `engine_sessions.go`: разрешение и привязка worktree-сессий, обновление с диска, `FindWakeTargets`.

## Code Map

- `internal/harness/engine.go`
- `internal/harness/engine_guidance.go`
- `internal/harness/engine_hooks.go`
- `internal/harness/engine_sessions.go`

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race ./internal/harness/...`
- `ctx agent spec validate --dir <wt> --change refactor-harness-engine-split`
