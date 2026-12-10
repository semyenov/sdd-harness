# Tasks: ThreadService Extraction and ContextPack Assemble Decomposition

- [x] 1. Add `internal/service/thread_service.go` (`ThreadStore`, `ThreadBundle`, `LoadThreadBundle`) and unit tests in `internal/service/thread_service_test.go`.
- [x] 2. Delegate thread bundle loading in `internal/api/thread_page_view.go` to `service.ThreadService`.
- [x] 3. Extract modular stage helpers from `Assemble` in `internal/contextpack/pack.go` into `internal/contextpack/pack_stages.go`.
- [x] 4. Run full verification: `go vet ./...`, `go test -race ./internal/service/... ./internal/api/... ./internal/contextpack/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
