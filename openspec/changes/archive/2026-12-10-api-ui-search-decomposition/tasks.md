# Tasks: Decompose UI Global Search Handler (internal/api/ui_search.go)

- [x] 1. Extract `normalizeUISearchParams`, `resolveNextInboxSearchItem`, and `handleUISearch` from `registerUISearchRoutes` in `internal/api/ui_search.go`.
- [x] 2. Run `go vet ./...`, `go test -race ./internal/api -run Search`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
