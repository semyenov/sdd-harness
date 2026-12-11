---
owned_paths:
  - internal/sources/publish_intents.go
  - internal/sources/publish_intents_test.go
  - internal/sources/confluence/client.go
  - internal/sources/confluence/client_test.go
  - internal/sources/git/sync.go
  - internal/sources/git/sync_test.go
  - internal/jobs/sync_worker_test.go
---
# Proposal: Пагинация и retry/backoff в Confluence DC sync + общий PublishPendingIntents

Основание: утвержденное командное предложение `b3a2f5ca-2a1f-46bd-913e-1d4c9556364e`.

## Why

В текущем контуре индексации источников знаний (`internal/sources/confluence/client.go` и `internal/sources/git/sync.go`) присутствуют три взаимосвязанных пробела надежности и сопровождаемости:

1. **Неполная индексация больших пространств Confluence Data Center:** `Client.FetchSpacePages` (`internal/sources/confluence/client.go:129-148`) выполняет единственный `GET /rest/api/content` с жестким усечением `limit` до `50` (при `limit <= 0 || limit > 200`), не читает `_links.next` и не обходит последующие страницы. Пространства с более чем 50 страницами индексируются частично и молча теряют остальной контент.
2. **Отсутствие retry/backoff при HTTP 429 и 503:** `Client.doGet` (`internal/sources/confluence/client.go:169-196`) немедленно завершает синхронизацию ошибкой при первом ответе HTTP `429 Too Many Requests` или `503 Service Unavailable`, не учитывая заголовок `Retry-After` и не выполняя экспоненциальный backoff. Кратковременный rate-limit или перезапуск ноды Confluence Data Center срывает проход синхронизации целиком.
3. **Дублирование публикации отложенных намерений OpenViking:** блок публикации `pendingPubs` (`BatchPutResources` с fallback на последовательный `PutResource` и обновлением статусов `PublicationConfirmed` / `PublicationDegraded` через `repo.MarkPublicationIntentResult`) дословно продублирован в `confluence.Sync` (`internal/sources/confluence/client.go:366-394`) и `gitsource.Sync` (`internal/sources/git/sync.go:323-349`). Любое исправление или развитие логики обработки намерений приходится синхронно повторять в обоих индексаторах.

## What Changes

1. **Пагинация `confluence.Client.FetchSpacePages` (`internal/sources/confluence/client.go`):**
   - Расширить `dcListResponse` полями `start`, `limit`, `size`, `_links.next`.
   - Выполнять последовательный обход страниц пространства по `_links.next` с ограничением размера одной HTTP-страницы (`PageSize`, по умолчанию `50`, верхняя граница `200`).
   - При `MaxPages <= 0` выгружать все доступные страницы пространства до исчерпания `_links.next` или пустого списка результатов; при `MaxPages > 0` останавливаться на заданном лимите страниц.
   - Корректно разрешать относительные пути `_links.next` (включая `BaseURL` с context-path, например `/confluence`), запрещать междоменные/разносхемные переходы (fail-closed, чтобы не утекали заголовки `Authorization`), защищаться от циклического `_links.next` и дедуплицировать `Page.ID` в рамках прохода.
2. **Retry/backoff в `confluence.Client.doGet` (`internal/sources/confluence/client.go`):**
   - Добавить ограниченный повтор для HTTP `429` и `503` (для обоих методов `FetchPage` и `FetchSpacePages`) с учетом заголовка `Retry-After` (целые секунды и HTTP-date RFC 9110, ограниченные `MaxBackoff`) и экспоненциальным backoff с джиттером при отсутствии `Retry-After`.
   - Немедленно прекращать повторы при отмене контекста (`ctx.Done()`) без утечки таймеров, а также завершаться без повторов при неповторяемых ошибках `4xx` (`400`, `401`, `403`, `404`).
   - После исчерпания попыток возвращать санитизированную ошибку `confluence DC HTTP <status>` без утечки учетных данных и сохранять прежние снимки материалов в PostgreSQL.
3. **Общий механизм `sources.PublishPendingIntents` (`internal/sources/publish_intents.go`):**
   - Вынести общую функцию `PublishPendingIntents` и типы `PendingPublication` / `PublishResult` в пакет `internal/sources` (внутри существующего C3-компонента `sources`).
   - Перевести `confluence.Sync` и `gitsource.Sync` на вызов `sources.PublishPendingIntents`, сохранив семантику пакетной публикации (`BatchPutResources`), последовательного fallback (`PutResource`), пометки неудавшихся намерений как `PublicationDegraded` (для последующего восстановления через `jobs.ReconcilePendingPublications`) и отслеживания количества опубликованных записей.
4. **Автоматизированные герметичные тесты (`internal/sources/`, `internal/sources/confluence/`, `internal/sources/git/`, `internal/jobs/`):**
   - Покрыть каждый позитивный и негативный сценарий дельта-спецификации `sources-and-personal-connectors`, включая проверку совместимости `jobs.RunSourceSyncByName` и `jobs.ReconcilePendingPublications`.

## Boundaries & Constraints

- **Always:**
  - Чистый Go 1.26+, единый `go.mod`, сохранение архитектуры двух бинарников (`cmd/ctx`, `cmd/ctx-serve`) и PostgreSQL 17.
  - Строгое соблюдение границ C3 в `openspec/architecture.yaml`: общий `PublishPendingIntents` располагается внутри компонента `sources` (`internal/sources`), импортирует только `internal/openviking` и `internal/store`, без циклов и без изменений `openspec/architecture.yaml`.
  - Сохранение границы OpenViking AGPL-3.0: немодифицированный контейнер, доступ только по HTTP/MCP, запись в `viking://resources/` только через governance-слой `control-plane` после fail-closed сканирования секретов и маскирования PII.
  - Полная обратная совместимость JSON-конфигурации `confluence.Config` в `sources.config` и контрактов существующих тестов (`TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage`, `TestSyncPublisherOutage`).
  - Все тесты герметичны (`httptest.NewServer`, `t.TempDir()`, без обращений к внешним серверам, хостовому `~/.ctx` и `.worktrees/`).
- **Ask First:**
  - Любые изменения SQL-схемы PostgreSQL, HTTP/OpenAPI/MCP-контрактов или C3-манифеста `openspec/architecture.yaml` (для данного изменения не требуются).
  - Расширение политики повторов на небезопасные методы или на неповторяемые коды `4xx`.
- **Never:**
  - Не логировать и не включать в тексты ошибок сырые учетные данные Confluence (PAT, логин, пароль), сырые тела HTTP-ответов или PII.
  - Не отправлять заголовки `Authorization` на хост или схему, отличающиеся от настроенного `Config.BaseURL`.
  - Не изменять `internal/store/`, `internal/api/`, `internal/mcp/`, `internal/openviking/`, `internal/harness/`, `cmd/`.

## Non-Goals

- Перевод `jobs.ReconcilePendingPublications` на `BatchPutResources` (реконсайлер индивидуально валидирует `exposure`, `zone`, `pending_delete` и fail-closed сканер на каждое намерение; он продолжает подбирать `degraded`/`pending` намерения, оставленные `PublishPendingIntents`).
- Изменение Confluence REST API на v2 (Confluence Data Center использует REST API v1 `/rest/api/content`).
- Добавление инкрементальной синхронизации Confluence по CQL `lastModified` или вебхуков.
- Изменение логики ретраев для других коннекторов (`jira`, `owa`, `achat`).
