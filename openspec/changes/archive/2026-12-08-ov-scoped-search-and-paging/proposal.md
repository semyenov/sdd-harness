---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/search.go
  - internal/openviking/client.go
  - internal/contextpack/pack.go
  - internal/contextpack/search.go
---

# Proposal: Прицельный семантический поиск (`FindOptions`), пагинация (`ListPage`/`TreePage`) и мульти-поиск (`GrepMulti`/`GlobMulti`) OpenViking

## Why

Сейчас `internal/contextpack/pack.go` (`Assemble`) и `internal/contextpack/search.go` (`HybridSearch`) вызывают `openviking.Searcher.Find(ctx, query, limit*2)` без передачи `TargetURIs` и `ScoreThreshold` в OpenViking — все `limit*2` слотов могут заполниться документами из нерелевантных репозиториев до пост-фильтрации в Go. Кроме того, `Browser` в `internal/openviking` поддерживает только непагинированные `Ls`/`Tree` и однокорневые `Grep`/`Glob`, хотя официальный Go SDK (`v0.0.7`) уже предоставляет `FindOptions` (`TargetURI` string/`[]string`, `ScoreThreshold`, `Tags`, `Level`), `ListPage`/`TreePage` (`HasMore`, `Offset`, `Limit`, `NodeLimit`, `LevelLimit`) и `GrepMulti`/`GlobMulti`.

## What Changes

1. **Адаптер `internal/openviking`:**
   - Добавить в `internal/openviking/interfaces.go` опциональные интерфейсы `ScopedSearcher` (`FindScoped(ctx, query, FindOptions)`) и `PagedBrowser` (`LsPage`, `TreePage`, `GrepMulti`, `GlobMulti`) вместе с компактными DTO (`FindOptions`, `ListOptions`, `TreeOptions`, `TreePage`, `GrepOptions`, `GlobOptions`), сохраняя полную обратную совместимость `Searcher` и `Browser`.
   - Реализовать `FindScoped`, `LsPage`, `TreePage`, `GrepMulti`, `GlobMulti` в `internal/openviking/search.go` с:
     - строгой валидацией всех URI под `viking://resources` (включая отказ на пустой список URI в `GrepMulti`/`GlobMulti`);
     - явной передачей boolean-указателей `IncludeProvenance: &false` и `ReadContent: &false` в `ovsdk.FindOptions` (инвариант `ov-fix-find-bool-opts`);
     - соблюдением `readTimeout`, `X-Request-ID`, circuit breaker и `wrapSanitizedError`.
2. **Сборка контекста (`internal/contextpack`):**
   - В `Assemble` (`internal/contextpack/pack.go`) и `HybridSearch` (`internal/contextpack/search.go`) использовать `openviking.ScopedSearcher.FindScoped` при его наличии, пробрасывая `TargetURIs`/`TargetURI`, `ScoreThreshold` и `Limit: limit*2` напрямую в OpenViking (с автоматическим fallback на `Searcher.Find`).
   - Сохранить Postgres-проверку `byURI` / `matchesTargetURIs` / `scoreThreshold` как fail-closed источник истины по видимости и отзыву материалов.

## Boundaries & Constraints

- **Always:**
  - Явно задавать `&includeProvenance` (`false`) и `&readContent` (`false`) в `ovsdk.FindOptions` (никогда не оставлять nil `*bool` из-за бага сериализации `setAny` в SDK).
  - Валидировать каждый URI в `TargetURIs` / `uris` строго под `viking://resources` до отправки HTTP-запроса.
  - Сохранять Postgres как авторитетный источник истины для exposure/revocation (ни один отозванный материал не может попасть в выдачу).
- **Ask First:**
  - Включение серверной сборки `SearchContext` вместо RRF-слияния в `contextpack.Assemble`.
- **Never:**
  - Не ломать обратную совместимость `Searcher` и `Browser` и существующих моков.
  - Не пропускать URI вне `viking://resources`.

## Non-Goals

- Пакетная запись `BatchWrite` и `EnsureDirectoryIndex` (отдельное изменение `ov-batch-sync-and-dir-index`).
- Замена RRF-слияния в `contextpack` на `SearchContext`.
