# Tasks: jira-readonly-connector

- [x] Создать OpenSpec изменение `openspec/changes/jira-readonly-connector/` с дельта-спецификацией `specs/sources-and-personal-connectors/spec.md`.
- [x] Реализовать read-only HTTP-клиент Jira (`internal/sources/jira/client.go`).
- [x] Реализовать форматирование тикетов в Markdown с provenance, fail-closed сканирование секретов и `ServerTriggerIngest` (`internal/sources/jira/ingest.go`).
- [x] Написать unit-тесты с `httptest.NewServer` (`internal/sources/jira/ingest_test.go`).
- [x] Подключить `jira` в `internal/jobs/connectors_worker.go`.
- [x] Выполнить `go vet` и `go test -race` для `internal/sources/jira/...` и `internal/jobs/...`.
