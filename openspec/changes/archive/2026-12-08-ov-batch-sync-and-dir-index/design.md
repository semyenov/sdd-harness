# Design: Пакетная запись (`BatchWrite`) и бережная индексация каталогов (`EnsureDirectoryIndex`)

## Architecture

1. **Опциональные интерфейсы (`internal/openviking/interfaces.go`):**
   - `BatchResource`: `URI`, `Title`, `Markdown`, `Meta map[string]any`.
   - `BatchPublisher`: `BatchPutResources(ctx context.Context, rootURI string, items []BatchResource) error`.
   - `DirectoryIndexer`: `EnsureDirectoryIndex(ctx context.Context, dirURI, fallbackAbstract string) error`.
2. **Реализация (`internal/openviking/batch.go`):**
   - `BatchPutResources`:
     - При пустом `items` или пустом `c.baseURL` возвращает `nil`.
     - Валидирует `rootURI` (через `validateConsistencyURI`, допускающий корень `viking://resources` и поддеревья без `%` и traversal) и каждый `item.URI` (через `validateResourceURI(item.URI, false)`).
     - Формирует `ovsdk.BatchWriteOperation` (`Mode: "replace"`, `Content`, отсортированные безопасные `Tags`) и делит список на чанки (`maxBatchItems = 50`, `maxBatchBytes = 1 << 20`).
     - Каждый чанк отправляется через `c.sdkFor(opCtx).BatchWrite(opCtx, cleanRoot, chunk, &ovsdk.BatchWriteOptions{Wait: &waitFalse, DeferProcessing: true})` с `doWithPathBusyRetry`, `withOpTimeout(ctx, max(c.writeTimeout, c.waitTimeout))` и `wrapSanitizedError`.
   - `EnsureDirectoryIndex`:
     - Валидирует `dirURI` через `validateConsistencyURI`.
     - Вызывает `c.sdkFor(opCtx).EnsureDirectoryIndex(opCtx, cleanDir, fallbackAbstract, &ovsdk.EnsureDirectoryIndexOptions{Wait: &waitFalse})` с `doWithPathBusyRetry` и `wrapSanitizedError`.
   - Compile-time assertions: `_ BatchPublisher = (*Client)(nil)` и `_ DirectoryIndexer = (*Client)(nil)`.
3. **Индексация каталогов (`internal/openviking/overviews.go`):**
   - `PublishDirectoryOverviews` проверяет `if indexer, ok := pub.(DirectoryIndexer); ok`: для каждого каталога вызывает `indexer.EnsureDirectoryIndex(ctx, dirURI, abstract)`. Если `pub` не реализует `DirectoryIndexer`, сохраняется прежняя запись `.abstract.md` и `.overview.md` через `PutResource`.
4. **Точки вызова синхронизации:**
   - `internal/sources/git/sync.go` и `internal/sources/confluence/client.go`: после `CommitSourceVersion` накапливают пару `(intentID, BatchResource)`; по завершении цикла (или при достижении порога чанка) сбрасывают батч через `BatchPublisher` (или поштучно через `PutResource` при отсутствии `BatchPublisher`), обновляя `MarkPublicationIntentResult` на `Confirmed` (при успехе) или `Degraded` (при ошибке).
   - `internal/api/server.go` (`RepublishOpenViking`): после существующего fail-closed pre-scan цикла (422 на любой секрет до отправки в OV) отправляет все очищенные материалы через `BatchPublisher.BatchPutResources(ctx, "viking://resources", items)` с fallback на `PutResource`.

## Code Map

- `internal/openviking/interfaces.go` — `BatchResource`, `BatchPublisher`, `DirectoryIndexer`.
- `internal/openviking/batch.go` — реализация `BatchPutResources`, `EnsureDirectoryIndex`, чанкинг и форматирование операций.
- `internal/openviking/batch_test.go` — unit-тесты на чанкинг, `409 path_busy` retry, валидацию URI, `EnsureDirectoryIndex` и `PublishDirectoryOverviews`.
- `internal/openviking/overviews.go` — переключение `PublishDirectoryOverviews` на `DirectoryIndexer` с fallback на `PutResource`.
- `internal/openviking/client_test.go` — обновление `TestSlugifyAndPublishDirectoryOverviewsAndSkills` под `/api/v1/content/ensure_directory_index`.
- `internal/sources/git/sync.go` и `internal/sources/git/sync_test.go` — батчевая публикация и тесты `BatchPublisher` + статусов `PublicationIntent`.
- `internal/sources/confluence/client.go` и `internal/sources/confluence/client_test.go` — батчевая публикация и тесты.
- `internal/api/server.go` и `internal/api/core_integrity_test.go` — батчевая перепубликация `RepublishOpenViking` с сохранением fail-closed сканирования.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/sources/... ./internal/api/... -run "TestBatch|TestEnsure|TestSlugify|TestSync|TestConfluence|TestRepublish"`
- `go build ./...`, `go vet ./...`
- `ctx agent spec validate --dir <wt> --change ov-batch-sync-and-dir-index`
