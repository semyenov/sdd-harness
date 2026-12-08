---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/batch.go
  - internal/openviking/overviews.go
  - internal/sources/
  - internal/api/server.go
---

# Proposal: Пакетная запись (`BatchWrite`) и бережная индексация каталогов (`EnsureDirectoryIndex`) OpenViking

## Why

Сейчас синхронизация Git ([internal/sources/git/sync.go](internal/sources/git/sync.go)), Confluence ([internal/sources/confluence/client.go](internal/sources/confluence/client.go)) и массовая перепубликация `RepublishOpenViking` ([internal/api/server.go](internal/api/server.go)) отправляют каждый документ отдельным HTTP-вызовом `PutResource` (`sdk.Write`), провоцируя шторм `409 path_busy` и лишние проходы индексатора. Кроме того, `PublishDirectoryOverviews` ([internal/openviking/overviews.go](internal/openviking/overviews.go)) безусловно перезаписывает `.abstract.md` и `.overview.md`, затирая более качественные VLM-саммари OpenViking. Официальный Go SDK (`v0.0.7`) предоставляет `BatchWrite` и `EnsureDirectoryIndex`.

## What Changes

1. **Адаптер `internal/openviking`:**
   - Добавить опциональные интерфейсы `BatchPublisher` (`BatchPutResources`) и `DirectoryIndexer` (`EnsureDirectoryIndex`) и структуру `BatchResource` в `internal/openviking/interfaces.go`.
   - Реализовать `BatchPutResources` (разбиение на батчи с ограничением по количеству элементов `<= 50` и объему полезной нагрузки `<= 1 MiB`, валидация `rootURI` и каждого `op.URI` строго под `viking://resources`, форматирование заголовка и тегов аналогично `PutResource`, явный `Wait: &waitFalse`, `doWithPathBusyRetry` и `wrapSanitizedError`) и `EnsureDirectoryIndex` в `internal/openviking/batch.go`.
   - Обновить `PublishDirectoryOverviews` в `internal/openviking/overviews.go`: при наличии `DirectoryIndexer` вызывать `EnsureDirectoryIndex(ctx, dirURI, abstract, false)` (сохраняя существующие VLM-саммари и используя `abstract` только как fallback), а для прочих реализаций `Publisher` сохранять fallback на `PutResource`.
2. **Источники и `RepublishOpenViking`:**
   - В `internal/sources/git/sync.go`, `internal/sources/confluence/client.go` и `internal/api/server.go` (`RepublishOpenViking`) после fail-closed сканирования секретов собирать очищенные документы и публиковать их через `BatchPublisher.BatchPutResources` (с автоматическим fallback на `PutResource` для не-batch публикаторов), обновляя статусы `PublicationIntent` (`Confirmed`/`Degraded`) по результатам батча.

## Boundaries & Constraints

- **Always:**
  - Выполнять fail-closed сканирование секретов (`gitleaks`) и маскирование PII **до** формирования батча и **до** любого вызова OpenViking.
  - Валидировать `rootURI` (`viking://resources` или поддерево) и каждый URI элемента строго под `viking://resources/` без path traversal.
  - Передавать явные boolean-указатели (`Wait: &waitFalse`) в `BatchWriteOptions` и `EnsureDirectoryIndexOptions`.
  - Сохранять 100% обратную совместимость контракта `Publisher` и существующих моков.
- **Ask First:**
  - Изменение схемы БД или статусов `PublicationIntent`.
- **Never:**
  - Не отправлять в `BatchWrite` непроверенные или содержащие секреты материалы.
  - Не писать в URI вне `viking://resources`.

## Non-Goals

- Фильтрованный поиск `FindOptions` и пагинация `ListPage`/`TreePage` (отдельное изменение `ov-scoped-search-and-paging`).
- Синхронизация пользователей/ACL OpenViking и бэкапы `.ovpack`.
