# Capability: ov-batch-sync-and-dir-index

## ADDED Requirements

### Requirement: Пакетная публикация ресурсов через `BatchWrite`
When `internal/openviking.Client` публикует набор очищенных документов через `BatchPutResources(ctx, rootURI, items)`, он SHALL валидировать `rootURI` и каждый `item.URI` строго под `viking://resources`, разбивать набор на ограниченные чанки (`<= 50` элементов и `<= 1 MiB`), отправлять каждый чанк в `sdk.BatchWrite` с явным `Wait: false`, `DeferProcessing: true`, retry на `409 path_busy` и санитизацией ошибок.

#### Scenario: Большой набор документов разбивается на чанки и повторяет `409 path_busy`
- **GIVEN** настроенный клиент `openviking.Client` и список из более чем 50 валидных документов под `viking://resources/git/repo/`
- **WHEN** вызывается `BatchPutResources(ctx, "viking://resources/git/repo", items)` и сервер возвращает `HTTP 409 path_busy` на первую попытку первого чанка
- **THEN** адаптер повторяет первый чанк с backoff, отправляет оставшиеся чанки через `POST /api/v1/content/batch-write` с `"wait": false` и завершается без ошибки

#### Scenario: Недопустимый URI в батче отклоняется до отправки HTTP-запроса
- **GIVEN** список `items`, содержащий хотя бы один URI вне `viking://resources/` или с path traversal
- **WHEN** вызывается `BatchPutResources`
- **THEN** метод возвращает `ErrInvalidURI` без единого HTTP-запроса к OpenViking

### Requirement: Бережная индексация каталогов через `EnsureDirectoryIndex`
When `PublishDirectoryOverviews` строит оглавление каталогов для `Publisher`, реализующего `DirectoryIndexer`, система SHALL вызывать `EnsureDirectoryIndex` с детерминированным `fallbackAbstract` вместо принудительной перезаписи `.abstract.md` и `.overview.md`, сохраняя существующие VLM-саммари OpenViking и оставляя fallback на `PutResource` для прочих реализаций `Publisher`.

#### Scenario: `PublishDirectoryOverviews` использует `EnsureDirectoryIndex` для `openviking.Client`
- **GIVEN** `openviking.Client`, реализующий `DirectoryIndexer`, и список опубликованных файлов под `viking://resources/specs/auth/`
- **WHEN** вызывается `PublishDirectoryOverviews(ctx, client, entries)`
- **THEN** клиент вызывает `POST /api/v1/content/ensure_directory_index` для `viking://resources` и дочерних каталогов с непустым `fallback_abstract` и `"wait": false`, не перезаписывая `.abstract.md`/`.overview.md` через `content/write`
