# Proposal: Синхронизация `api/openapi.json` и `internal/hubclient` (`sync-openapi-and-hubclient`)

## Why

В GitHub Actions workflow `release.yml` для тега `v0.1.1` упал тест `TestExportOpenAPI30` (`openapi_export_test.go:65: api/openapi.json is out of date; run make gen-hubclient`), из-за чего релиз не был опубликован.

## What Changes

1. Выполнить `make gen-hubclient` для актуализации `api/openapi.json` и сгенерированного клиента `internal/hubclient`.
2. Проверить прохождение `TestExportOpenAPI30`, `go test -race ./internal/api/... ./internal/hubclient/...`, `ctx agent spec validate` и `ctx agent arch check`.

## Boundaries & Constraints

- **Always:**
  - Использовать штатный генератор `make gen-hubclient` без ручной правки сгенерированных файлов.
- **Ask First:**
  - Если генерация затронет ручной код или сломает существующие вызовы `hubclient`.
- **Never:**
  - Не отключать и не ослаблять `TestExportOpenAPI30`.

## Non-Goals

- Изменение HTTP API контрактов.
