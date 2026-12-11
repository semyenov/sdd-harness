---
owned_paths:
  - internal/openviking/resilience.go
  - internal/openviking/client.go
  - internal/openviking/client_test.go
  - internal/jobs/sync_worker.go
  - internal/jobs/sync_worker_test.go
  - internal/jobs/publication_reconciler.go
  - internal/jobs/publication_reconciler_test.go
---
# Proposal: Прозрачные ошибки в River-воркерах и реконсайлере публикаций

Основание: утвержденное командное предложение `5b45d9cf-00ee-416e-a0ee-9d28eb54cac7` ("Прозрачные ошибки в River-воркерах и реконсайлере публикаций").

## Why

Текущая обработка ошибок в контуре фоновой синхронизации источников и реконсиляции публикаций OpenViking скрывает реальные причины сбоев и замедляет диагностику инцидентов:

1. **Потеря структурированных метаданных в `internal/openviking/resilience.go`:** функции `wrapSanitizedError` (`internal/openviking/resilience.go:174-198`), `doSDKCall`, `doSDKWriteRetry` и `Relations` (`internal/openviking/client.go:513`) форматируют HTTP-статусы `4xx`/`5xx`/`409` и состояние разомкнутого `circuit breaker` в плоскую строку через `fmt.Errorf`, не экспортируя типизированную ошибку (`Kind`, `StatusCode`, `Code`) и сентинел `ErrCircuitOpen`. Вышестоящие воркеры не могут надежно классифицировать причину сбоя через `errors.As`/`errors.Is`.
2. **Схлопывание всех ошибок в `internal/jobs/sync_worker.go`:** `SyncSourceWorker.Work` (`internal/jobs/sync_worker.go:107-112`) оборачивает любую ошибку выполнения в безликую строку `"sync execution error"`, теряя класс сбоя (HTTP-статус OpenViking/источника, `circuit_open`, `timeout`, `transport`, `source_not_found`) и контекст источника в логах River. Одновременно `SyncAllWorker.fanout` теряет цепочку `Unwrap()`, а `ReconcileAuthoritativeProjectionsWithOptions` может пропускать сырой текст ошибки хранилища в `err.Error()`.
3. **Утрата диагностики и тихий сброс ошибок в `internal/jobs/publication_reconciler.go`:** `sanitizePublicationError` (`internal/jobs/publication_reconciler.go:294-310`) сводит ответы HTTP `4xx`, `5xx`, `409` и состояние `circuit_open` к одному сообщению `"remote publication failed (outcome unknown)"`, а строка `_ = pendingErr` (`internal/jobs/publication_reconciler.go:162-163`) молча отбрасывает ошибки этапа `ReconcilePendingPublications`, позволяя `ReconcileAuthoritativeProjectionsWithOptions` завершиться с `err == nil` при реальном сбое публикации или удаления.

## What Changes

1. **Структурированный тип ошибок в `internal/openviking/resilience.go` и `internal/openviking/client.go`:**
   - Ввести перечисление `ErrorKind` (`http_4xx`, `http_5xx`, `conflict_409`, `circuit_open`, `timeout`, `canceled`, `transport`), сентинел `ErrCircuitOpen` и тип `*RemoteError` с полями `Op`, `URI`, `Kind`, `StatusCode`, `Code`, `Sentinel`, `Cause` и поддержкой `Unwrap() []error`.
   - Перевести `wrapSanitizedError`, `doSDKCall`, `doSDKWriteRetry` и `Relations` на возврат `*RemoteError` с сохранением полной обратной совместимости по `errors.Is` (`ErrUnavailable`, `ErrPathBusy`, `ErrNotFound`, `context.DeadlineExceeded`, `context.Canceled`) и строгой allowlist-очисткой `Code` без утечки сырых ответов, токенов и PII.
2. **Прозрачная безопасная классификация ошибок в `internal/jobs/publication_reconciler.go`:**
   - Обновить `sanitizePublicationError(err error) string` для извлечения `*openviking.RemoteError` и стандартных сентинелов с сохранением точного HTTP-статуса и безопасной категории (`circuit_open`, `conflict_409`, `http_4xx`, `http_5xx`, `timeout`, `canceled`, `transport`, fallback `outcome unknown`), при строгом исключении сырых payload, секретов и PII.
   - Убрать молчаливое игнорирование `_ = pendingErr` в `ReconcileAuthoritativeProjectionsWithOptions`: логировать безопасные структурированные поля через `slog.Warn`, включать санитизированную ошибку этапа `pending` в итоговый `errors.Join` и блокировать публикацию обзоров каталогов при ошибке `pending`.
   - Обернуть ошибки `repo.ListPendingPublicationIntents` и `repo.ListURIOwnership` в безопасную санитизированную ошибку с сохранением `Unwrap()`, чтобы сырой текст ошибок БД не попадал в `err.Error()`.
3. **Прозрачные санитизированные ошибки River-воркеров в `internal/jobs/sync_worker.go`:**
   - Обновить `SyncSourceWorker.Work`, `SyncAllWorker.fanout` и `ReconcilePublicationsWorker.Work` так, чтобы они формировали безопасное диагностическое сообщение с категорией сбоя, HTTP-статусом (при наличии) и именем источника, сохраняя `Unwrap()` для `errors.Is`/`errors.As` и гарантируя отсутствие утечки сырых секретов и PII в `err.Error()`.
4. **Автоматизированные герметичные тесты (`internal/openviking/client_test.go`, `internal/jobs/publication_reconciler_test.go`, `internal/jobs/sync_worker_test.go`):**
   - Покрыть все позитивные и негативные сценарии спецификации `openviking-and-context-pack`, включая проверку отсутствия утечки секретов и PII и сохранение совместимости существующих тестов.

## Boundaries & Constraints

- **Always:**
  - Чистый Go 1.26+, единый `go.mod`, два бинарника (`cmd/ctx`, `cmd/ctx-serve`), PostgreSQL 17.
  - Строгое соблюдение C3-границ `openspec/architecture.yaml`: `internal/openviking` остается листовым компонентом (без внутренних импортов, включая `internal/security`); `internal/jobs` использует только разрешенные импорты (`contracts`, `notify`, `openviking`, `security`, `sources`, `store`).
  - Сохранение границы OpenViking AGPL-3.0: немодифицированный внешний контейнер, доступ только по HTTP/SDK и MCP; запись в `viking://resources/` проходит исключительно через governance-слой `control-plane` после fail-closed сканирования секретов и маскирования PII.
  - Fail-closed безопасность: ни в `err.Error()`, ни в `LastError`, ни в `slog` не попадают сырые тела HTTP-ответов, учетные данные, заголовки авторизации или персональные данные.
  - Полная герметичность тестов (`httptest.NewServer`, `store.NewMemoryStore()`, `t.TempDir()`, без обращений к `~/.ctx`, `.worktrees/` и внешним хостам).
- **Ask First:**
  - Любые изменения SQL-схемы PostgreSQL, HTTP/OpenAPI/MCP-контрактов, публичных сигнатур `store.Repository` или C3-манифеста `openspec/architecture.yaml` (для данного изменения не требуются).
  - Изменение политики срабатывания `gobreaker` (какие коды размыкают breaker) или параметров `MaxAttempts` River.
- **Never:**
  - Не включать сырой `err.Error()` от сторонних библиотек, БД или HTTP-ответов в публичные строки ошибок River-воркеров или в `publication_intents.last_error`.
  - Не нарушать обратную совместимость `errors.Is(err, openviking.ErrUnavailable)`, `ErrPathBusy`, `ErrNotFound`, `context.DeadlineExceeded`, `context.Canceled`.
  - Не изменять `internal/store/`, `internal/api/`, `internal/mcp/`, `internal/harness/`, `cmd/`.

## Non-Goals

- Изменение контракта `sources.PublishPendingIntents` (`internal/sources/publish_intents.go`): функция уже пробрасывает исходную ошибку OpenViking (`err`) в `gitsource.Sync` / `confluence.Sync` -> `RunSourceSyncByName` -> `SyncSourceWorker.Work`, а ее собственная спецификация для статусов батча остается неизменной.
- Изменение схемы таблицы `publication_intents` или добавление новых колонок/миграций PostgreSQL.
- Изменение логики повторных попыток `doWithPathBusyRetry` или порогов `circuitBreaker` в `internal/openviking`.
- Добавление новых HTTP-эндпоинтов, UI-экранов или MCP-инструментов для отображения ошибок River.
