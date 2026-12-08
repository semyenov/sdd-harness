---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/
---

# Proposal: Унификация вызовов OpenViking Go SDK и консолидация интерфейсов (`refactor-openviking-sdk`)

## Why

После последовательного добавления `Observer`, `ConsistencyManager`, `BatchPublisher`, `DirectoryIndexer`, `ScopedSearcher`, `PagedBrowser`, `ACLAdmin`, `PackManager` и `SkillManager` в `internal/openviking/` в 15+ методах дублируется один и тот же 18-строчный шаблон (`baseURL`/`sdk` guard -> `breaker.allow()` -> `withOpTimeout` -> `sdkFor(opCtx)` -> `shouldRecordBreakerFailure` / `recordFailure` / `releaseProbe` / `recordSuccess` -> `wrapSanitizedError`), в `client.go` дублируются форматтеры/декодеры (`formatResourceContent`, `extractSafeTags`, `decodeGrepMatches`, `decodeGlobMatches`), а публичные интерфейсы разбросаны по 4 файлам.

## What Changes

1. Добавить в `internal/openviking/resilience.go` типобезопасные generic-хелперы `doSDKCall[T]` (для read/single-shot операций с circuit breaker, `withOpTimeout` и `wrapSanitizedError`) и `doSDKWriteRetry[T]` (дополнительно с `doWithPathBusyRetry` на `409 path_busy`).
2. Собрать все экспортируемые интерфейсы и их DTO (`BatchResource`, `BatchPublisher`, `DirectoryIndexer`, `FindOptions`, `ScopedSearcher`, `ListOptions`, `TreeOptions`, `TreePage`, `GrepOptions`, `GlobOptions`, `PagedBrowser`, `ACLAdmin`, `PackManager`, `SkillSummary`, `SkillValidation`, `SkillManager`) в `internal/openviking/interfaces.go`.
3. Перевести `client.go`, `observer.go`, `search.go`, `batch.go`, `skills.go`, `acl_pack.go` на общие хелперы `doSDKCall`/`doSDKWriteRetry` и удалить дубли форматирования тегов/контента и парсинга `Grep`/`Glob` в `client.go`.

## Boundaries & Constraints

- **Always:** строго нулевое изменение публичного API, HTTP-контрактов, семантики ошибок (`ErrInvalidURI`, `ErrPathBusy`, `ErrNotFound`, `ErrUnavailable`) и circuit breaker; все существующие тесты `go test -race ./internal/openviking/...` обязаны пройти без ослабления проверок.
- **Ask First:** изменение сигнатур экспортируемых типов или методов.
- **Never:** не ослаблять валидацию URI, санитизацию ошибок или защиту circuit breaker.

## Non-Goals

- Изменение поведения `Relations`/`Link`/`Unlink` или добавление новых SDK-эндпоинтов.
