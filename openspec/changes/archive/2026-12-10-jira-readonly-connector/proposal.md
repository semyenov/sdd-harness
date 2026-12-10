# Proposal: jira-readonly-connector

## Why

Командам разработки часто требуется подтягивать контекст из тикетов Jira (описание задачи, статус, комментарии) в спецификации, предложения (`/proposals`) и рабочие задачи без ручного копирования и без риска случайной модификации Jira или утечки секретов.

## What Changes

- Добавляется read-only коннектор `internal/sources/jira` на чистом Go (`net/http`, TLS 1.2+, опциональный кастомный CA), поддерживающий аутентификацию Bearer PAT и Basic Auth.
- Коннектор выполняет исключительно HTTP `GET`-запросы к Jira REST API v2/v3 (`/rest/api/2/issue/{key}` и `/rest/api/2/search?jql=...`) без каких-либо операций записи в Jira.
- Тикеты форматируются в Markdown (ключ, summary, status, description, комментарии) с явным provenance (`trust_level: external_evidence`, `ticket_key`).
- Перед использованием содержимое тикета проходит fail-closed проверку секретов и маскирование PII через `security.Scanner.SanitizeForIngestion`.
- В `internal/jobs/connectors_worker.go` добавляется поддержка провайдера `jira` в `ConnectorRuntime` и `RunConnectorTriggerIngest`.

## Impact

- Затрагиваемые пакеты: `internal/sources/jira` (новый), `internal/jobs/connectors_worker.go`.
- Существующие коннекторы (`owa`, `achat`) и их тесты не ломаются.
- Прямая запись в `viking://resources/` не выполняется; все материалы проходят через governance-слой (`/proposals`).
