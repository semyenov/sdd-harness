# Spec Delta: sync-openapi-and-hubclient

## ADDED Requirements

### Requirement: Актуальность `api/openapi.json` для релиза
The committed `api/openapi.json` and generated `internal/hubclient` MUST match the output of `make gen-hubclient` so that `TestExportOpenAPI30` passes in CI and release workflows.

#### Scenario: TestExportOpenAPI30 проходит без расхождений
- GIVEN обновлены `api/openapi.json` и `internal/hubclient` через `make gen-hubclient`
- WHEN запускается `go test -run TestExportOpenAPI30 ./internal/api`
- THEN тест завершается успешно (PASS) без ошибки `api/openapi.json is out of date`
