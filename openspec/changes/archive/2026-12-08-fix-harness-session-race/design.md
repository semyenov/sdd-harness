# Design: Устранение гонки данных `SessionBinding` в `internal/harness`

## Architecture

- `resolveSession` под `e.mu.Lock()` обновляет запись в `e.sessions[key]`, но возвращает снимок-копию (`cloneSessionBinding(s)`), чтобы конкурентные вызовы `Handle` читали иммутабельный для данного вызова снимок `SessionBinding`.
- Точечные обновления состояния сессии (`StopRetries`, `SpecDrifted`, `InitialSpecSyncDone` и др.) выполняются через защищенные `e.mu.Lock()` хелперы `Engine.updateSession(worktreeRoot, fn)` (проверим все записи в поля `sess.*` в `engine*.go`).

## Code Map

- `internal/harness/engine_sessions.go` — `cloneSessionBinding` и возврат копии из `resolveSession`.
- `internal/harness/engine.go`, `engine_guidance.go`, `engine_hooks.go` — защищенные обновления состояния сессии под `e.mu`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race -count=3 ./internal/harness/...`
- `ctx agent spec validate --dir <wt> --change fix-harness-session-race`
