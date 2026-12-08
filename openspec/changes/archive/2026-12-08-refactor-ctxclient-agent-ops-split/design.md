# Design: Декомпозиция `internal/ctxclient/agent_ops.go`

## Architecture

Перенос существующих функций внутри пакета `ctxclient` по 4 файлам с сохранением всех сигнатур:
- `agent_ops.go`: верхнеуровневые операции `FinishChange`, `CleanReviewDiff`, `MarkTaskDone`, `ListChangeTasks`.
- `agent_finish_paths.go`: preflight и безопасность путей/симлинков.
- `agent_finish_commit.go`: staging, проверка снимка, коммит, rollback, архивные пути.
- `agent_finish_merge.go`: семантическое 3-way слияние OpenSpec.

## Code Map

- `internal/ctxclient/agent_ops.go`
- `internal/ctxclient/agent_finish_paths.go`
- `internal/ctxclient/agent_finish_commit.go`
- `internal/ctxclient/agent_finish_merge.go`

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race ./internal/ctxclient/...`
- `ctx agent spec validate --dir <wt> --change refactor-ctxclient-agent-ops-split`
