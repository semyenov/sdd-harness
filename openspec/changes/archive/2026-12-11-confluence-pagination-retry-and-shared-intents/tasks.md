# Tasks: confluence-pagination-retry-and-shared-intents

## Slice 1: Общий механизм `sources.PublishPendingIntents`

- [x] Создать `internal/sources/publish_intents.go` (пакет `sources`) с типами `PendingPublication`, `PublishResult` и функцией `PublishPendingIntents` (поддержка `openviking.BatchPublisher`, последовательный fallback `PutResource`, перевод статусов намерений `PublicationConfirmed` / `PublicationDegraded`, корректная обработка `ov == nil` и пустого списка).
- [x] Добавить герметичные unit-тесты в `internal/sources/publish_intents_test.go`, покрывающие успешный батч, сбой батча (`degraded`), успешный и частично неуспешный последовательный fallback (`confirmed` / `degraded` / `pending`), `ov == nil` и пустой список.

## Slice 2: Пагинация и retry/backoff в `internal/sources/confluence`

- [x] Расширить `confluence.Config` (опциональные обратно совместимые поля `PageSize`, `MaxRetries`, `RetryBaseBackoffMS`, `RetryMaxBackoffMS`) и `dcListResponse` (`start`, `limit`, `size`, `_links.next`) в `internal/sources/confluence/client.go`.
- [x] Реализовать пагинацию в `Client.FetchSpacePages` (`internal/sources/confluence/client.go`): обход `_links.next`, корректное разрешение context-path, сохранение `expand`, дедупликация `Page.ID`, соблюдение `MaxPages` (и полный обход при `MaxPages <= 0`), fail-closed блокировка междоменных/разносхемных `_links.next`, защита от циклов и предохранитель числа запросов.
- [x] Реализовать ограниченный retry/backoff в `Client.doGet` (`internal/sources/confluence/client.go`) для HTTP `429` и `503` с разбором `Retry-After` (целые секунды и HTTP-date, ограниченные `MaxBackoff`), экспоненциальным backoff с джиттером, закрытием `resp.Body` перед повтором, немедленным отказом без повторов на неповторяемых `4xx` (`400`/`401`/`403`/`404`) и немедленным прерыванием по `ctx.Done()`.
- [x] Добавить герметичные `httptest` тесты в `internal/sources/confluence/client_test.go` на все позитивные и негативные сценарии пагинации и retry/backoff, сохранив зелеными существующие тесты.

## Slice 3: Интеграция `PublishPendingIntents` в `confluence.Sync`, `gitsource.Sync` и проверка `internal/jobs`

- [x] Перевести `confluence.Sync` (`internal/sources/confluence/client.go`) на `sources.PublishPendingIntents` и добавить дедупликацию `Page.ID` между `PageIDs` и `SpaceKeys`, удалив дублирующийся блок публикации `pendingPubs`.
- [x] Перевести `gitsource.Sync` (`internal/sources/git/sync.go`) на `sources.PublishPendingIntents`, удалив дублирующийся блок публикации `pendingPubs` и сохранив контракт `TestSyncPublisherOutage` и реконсиляции удаленных материалов.
- [x] Расширить тесты `internal/sources/git/sync_test.go` (пакетная публикация и перевод намерений в `degraded` при сбое `BatchPublisher`) и `internal/jobs/sync_worker_test.go` (интеграция `RunSourceSyncByName` с пагинированным Confluence DC и санитизированной ошибкой после исчерпания ретраев + последующий подбор `degraded` намерений).

## Scenario -> Test Mapping

| Scenario (`specs/sources-and-personal-connectors/spec.md`) | Automated Test | Package / File |
| --- | --- | --- |
| Синхронизация страницы Confluence DC с PAT и пользовательским CA | `TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage` | `internal/sources/confluence/client_test.go` |
| Сохранение предыдущих снимков при временной недоступности Confluence | `TestSyncPagesRedactsBlocksAndPreservesSnapshotOnOutage` | `internal/sources/confluence/client_test.go` |
| Многостраничная выгрузка пространства через `_links.next` с context-path и дедупликацией | `TestFetchSpacePagesPaginationContextPathAndDedup` | `internal/sources/confluence/client_test.go` |
| Ограничение выгрузки пространства явным лимитом `MaxPages` | `TestFetchSpacePagesRespectsMaxPagesCap` | `internal/sources/confluence/client_test.go` |
| Fail-closed блокировка междоменной ссылки `_links.next` без утечки `Authorization` | `TestFetchSpacePagesBlocksCrossOriginNextLink` | `internal/sources/confluence/client_test.go` |
| Прерывание бесконечного цикла при повторяющемся `_links.next` | `TestFetchSpacePagesDetectsPaginationLoop` | `internal/sources/confluence/client_test.go` |
| Восстановление после временных HTTP `429` с `Retry-After` и HTTP `503` | `TestDoGetRetriesOn429RetryAfterAnd503` | `internal/sources/confluence/client_test.go` |
| Немедленный отказ без ретраев при HTTP `401` и `404` | `TestDoGetDoesNotRetryNonRetryable4xx` | `internal/sources/confluence/client_test.go` |
| Немедленное прерывание backoff при отмене контекста | `TestDoGetAbortsBackoffOnContextCancel` | `internal/sources/confluence/client_test.go` |
| Пакетная публикация намерений в `git` и `confluence` через общий `PublishPendingIntents` | `TestPublishPendingIntentsBatchSuccess`, `TestSyncUsesSharedPublishPendingIntentsBatch` | `internal/sources/publish_intents_test.go`, `internal/sources/git/sync_test.go`, `internal/sources/confluence/client_test.go` |
| Сбой пакетной публикации переводит все намерения батча в `degraded` | `TestPublishPendingIntentsBatchFailureMarksDegraded`, `TestSyncBatchFailureReconcilesLater` | `internal/sources/publish_intents_test.go`, `internal/sources/git/sync_test.go`, `internal/jobs/sync_worker_test.go` |
| Частичный сбой последовательного fallback сохраняет границы статусов намерений | `TestPublishPendingIntentsSequentialPartialFailure` | `internal/sources/publish_intents_test.go` |
| Пустой список намерений или `nil` Publisher обрабатываются как no-op | `TestPublishPendingIntentsNoOpOnNilOrEmpty` | `internal/sources/publish_intents_test.go` |

## Verification

- [x] Запустить точечные тесты с детектором гонок: `go test -race -v ./internal/sources/... ./internal/jobs/...` (все тесты герметичны, без обращения к хостовому `~/.ctx`, внешним хостам и `.worktrees/`).
- [ ] Запустить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
- [x] Запустить `ctx agent arch check --dir .` и убедиться в отсутствии нарушений C3-границ.
