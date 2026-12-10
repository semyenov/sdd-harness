# Delta Specification: sources-and-personal-connectors

## ADDED Requirements

### Requirement: Read-only коннектор Jira (REST API v2/v3)
Пакет `internal/sources/jira` SHALL предоставлять read-only HTTP-клиент на чистом Go (`net/http`, TLS 1.2+, опциональный кастомный CA), поддерживающий аутентификацию Bearer PAT и Basic Auth, и выполняющий исключительно `GET`-запросы к Jira REST API (`/rest/api/2/issue/{key}` и `/rest/api/2/search?jql=...`, с опциональной версией API `3`) без операций записи в Jira. Загруженные тикеты (ключ, summary, status, description, комментарии) MUST форматироваться в Markdown с явным provenance (`trust_level: external_evidence`, `ticket_key`). Перед использованием в системе содержимое тикета MUST проходить fail-closed проверку секретов и маскирование PII через `security.Scanner.SanitizeForIngestion`; при обнаружении секрета загрузка блокируется с ошибкой `ErrSecretBlocked`. Воркер `internal/jobs/connectors_worker.go` SHALL поддерживать провайдер `jira` в `ConnectorRuntime` и `RunConnectorTriggerIngest`, создавая предложения без прямой записи в `viking://resources/`.

#### Scenario: Успешная загрузка тикета Jira по ключу с Bearer PAT и provenance
- **GIVEN** настроенный `jira.Client` с Bearer PAT и тестовый HTTP-сервер Jira, отвечающий на `GET /rest/api/2/issue/PROJ-123`
- **WHEN** вызывается `jira.IngestIssue` с чистым тикетом и `security.Scanner`
- **THEN** выполняется только `GET`-запрос с заголовком `Authorization: Bearer <PAT>`
- **AND** возвращается `IngestItem` с Markdown, содержащим ключ, summary, status, description, комментарии и provenance (`trust_level: external_evidence`, `ticket_key: PROJ-123`)

#### Scenario: Fail-closed блокировка секрета в тикете Jira
- **GIVEN** тикет Jira содержит секретный ключ в описании или комментарии
- **WHEN** вызывается `jira.IngestIssue` или `jira.IngestJQL` с `security.Scanner`
- **THEN** обработка завершается ошибкой `ErrSecretBlocked` без возврата сырого секрета

#### Scenario: Ошибка HTTP от сервера Jira
- **GIVEN** сервер Jira возвращает HTTP `404` или `500`
- **WHEN** вызывается `jira.Client.GetIssue` или `jira.Client.SearchIssues`
- **THEN** клиент возвращает ошибку с кодом статуса HTTP без утечки учетных данных
