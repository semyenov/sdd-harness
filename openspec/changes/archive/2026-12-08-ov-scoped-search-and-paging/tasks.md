# Tasks: ov-scoped-search-and-paging

- [x] 1. Добавить `FindOptions`, `ScopedSearcher`, `ListOptions`, `TreeOptions`, `TreePage`, `GrepOptions`, `GlobOptions` и `PagedBrowser` в `internal/openviking/interfaces.go` и реализовать `FindScoped`, `LsPage`, `TreePage`, `GrepMulti`, `GlobMulti` в `internal/openviking/search.go` (с делегированием `Find` в `client.go`)
- [x] 2. Добавить unit-тесты в `internal/openviking/search_test.go` на wire JSON `FindScoped` (string/array `target_uri`, явные `false` bool-поля, `score_threshold`, `tags`, `level`), `LsPage`/`TreePage` (`has_more`, `offset`, `limit`), `GrepMulti`/`GlobMulti` и валидацию URI
- [x] 3. Обновить `internal/contextpack/pack.go` (`Assemble`) и `internal/contextpack/search.go` (`HybridSearch`) для использования `ScopedSearcher` с пробросом `TargetURIs`/`TargetURI` и `ScoreThreshold` (с fallback на `Searcher`) и добавить тесты в `internal/contextpack/pack_test.go`
- [x] 4. Выполнить `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/... ./internal/contextpack/...` и `ctx agent spec validate`
