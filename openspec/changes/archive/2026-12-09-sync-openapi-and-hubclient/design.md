# Design: Синхронизация `api/openapi.json` и `internal/hubclient` (`sync-openapi-and-hubclient`)

## Architecture

Запуск `make gen-hubclient` обновляет `api/openapi.json` из текущего Huma v2 роутера (`cmd/ctx-serve --dump-openapi`) и перегенерирует клиент в `internal/hubclient`.

## Code Map

- `api/openapi.json` -- актуальная OpenAPI 3.0/3.1 спецификация.
- `internal/hubclient/*.gen.go` -- перегенерированный Go-клиент.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Автогенерация `make gen-hubclient` и `TestExportOpenAPI30` пройдены.

## Verification Strategy

- `go test -race -run TestExportOpenAPI30 ./internal/api`
- `go test -race ./internal/hubclient/...`
- `go vet ./...`
- `ctx agent spec validate --dir . --change sync-openapi-and-hubclient`
- `ctx agent arch check --dir .`
