# Design: Прицельный семантический поиск (`FindOptions`), пагинация и мульти-поиск OpenViking

## Architecture

1. **Опциональные интерфейсы (`internal/openviking/interfaces.go`):**
   - `FindOptions`: `TargetURIs []string`, `Limit int`, `ScoreThreshold float64`, `Tags []string`, `Level []int`.
   - `ScopedSearcher`: `FindScoped(ctx context.Context, query string, opts FindOptions) ([]SemanticHit, error)`.
   - `ListOptions`: `Offset int`, `Limit int`, `NodeLimit int`, `Recursive bool`, `Tags []string`.
   - `TreeOptions`: `Offset int`, `Limit int`, `NodeLimit int`, `LevelLimit *int`, `DirectoriesOnly bool`, `Tags []string`.
   - `TreePage`: `Entries []TreeEntry`, `HasMore bool`.
   - `GrepOptions`: `CaseInsensitive bool`, `NodeLimit *int`, `LevelLimit *int`, `Tags []string`.
   - `GlobOptions`: `NodeLimit *int`, `Tags []string`.
   - `PagedBrowser`: `LsPage`, `TreePage`, `GrepMulti`, `GlobMulti`.
2. **Реализация (`internal/openviking/search.go`):**
   - `FindScoped`:
     - Валидирует каждый URI в `opts.TargetURIs` через `validateConsistencyURI` (строго под `viking://resources`, без `%` и traversal). Если список пуст — `"viking://resources"`; если 1 элемент — `string`; если `> 1` — `[]string`.
     - Всегда передает `IncludeProvenance: &false`, `ReadContent: &false`; `ScoreThreshold: &threshold` только когда `opts.ScoreThreshold > 0`; `Tags` (отфильтрованные через `isSafeTagToken`) и `Level` (только `0..2`) при непустых срезах.
     - Защищено `c.breaker` и `readTimeout`.
   - `(*Client).Find` в `client.go` делегирует в `FindScoped(ctx, query, FindOptions{Limit: limit})`.
   - `LsPage` / `TreePage`: валидируют `vikingURI` через `validateConsistencyURI`, вызывают `sdk.ListPage` / `sdk.TreePage`, возвращают `TreePage{Entries, HasMore}` (с circuit breaker и `readTimeout`).
   - `GrepMulti` / `GlobMulti`: отклоняют пустой срез `uris` и любой невалидный URI с `ErrInvalidURI` до HTTP-вызова, вызывают `sdk.GrepMulti` / `sdk.GlobMulti` и переиспользуют парсеры ответов `Grep`/`Glob`.
   - Compile-time assertions: `_ ScopedSearcher = (*Client)(nil)` и `_ PagedBrowser = (*Client)(nil)`.
3. **Интеграция в `internal/contextpack`:**
   - `pack.go` (`Assemble`): если `ov` реализует `openviking.ScopedSearcher`, вызывает `FindScoped(semCtx, query, openviking.FindOptions{TargetURIs: req.TargetURIs, Limit: limit * 2, ScoreThreshold: scoreThreshold})`; иначе fallback на `Searcher.Find`.
   - `search.go` (`HybridSearch`): аналогично передает `TargetURIs` (из `opts.TargetURI`, если задан) и `ScoreThreshold: threshold` в `FindScoped`, с fallback на `Searcher.Find`.
   - Пост-фильтрация по Postgres `byURI`, `matchesTargetURIs` и `scoreThreshold` сохраняется без ослабления.

## Code Map

- `internal/openviking/interfaces.go` — `FindOptions`, `ScopedSearcher`, `ListOptions`, `TreeOptions`, `TreePage`, `GrepOptions`, `GlobOptions`, `PagedBrowser`.
- `internal/openviking/search.go` — реализация `FindScoped`, `LsPage`, `TreePage`, `GrepMulti`, `GlobMulti` и общие парсеры ответов.
- `internal/openviking/client.go` — делегирование `Find` в `FindScoped`.
- `internal/openviking/search_test.go` — `httptest`-тесты на wire JSON `FindScoped`, пагинацию `LsPage`/`TreePage`, `GrepMulti`/`GlobMulti` и валидацию URI.
- `internal/contextpack/pack.go` и `internal/contextpack/search.go` — проброс `TargetURIs`/`TargetURI` и `ScoreThreshold` через `ScopedSearcher`.
- `internal/contextpack/pack_test.go` — тесты на `ScopedSearcher`, fallback на `Searcher` и fail-closed фильтрацию отозванных материалов.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/contextpack/...`
- `go build ./...`, `go vet ./...`
- `ctx agent spec validate --dir <wt> --change ov-scoped-search-and-paging`
