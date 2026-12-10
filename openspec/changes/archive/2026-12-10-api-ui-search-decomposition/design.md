# Design: Decompose UI Global Search Handler (internal/api/ui_search.go)

## Architecture

Intra-package decomposition in `internal/api/ui_search.go`:
- `registerUISearchRoutes(api huma.API, deps Dependencies)`: thin 10-line Huma registration delegating to `handleUISearch`.
- `normalizeUISearchParams(in *UISearchInput) (query string, limit int, mode string, err error)`: trims/truncates query to 120 runes, clamps limit to `1..10` (default 5), validates mode (`all|exact|semantic`).
- `resolveNextInboxSearchItem(ctx context.Context, deps Dependencies, actor *store.Actor, scopeResolver *repoScopeResolver, activeScope string) (*UISearchItem, error)`: computes the top-priority open inbox item for Cmd+K quick jump.
- `handleUISearch(ctx context.Context, deps Dependencies, in *UISearchInput) (*UISearchOutput, error)`: orchestrates auth, params, next-inbox resolution, exact/semantic search.

## Code Map

- `internal/api/ui_search.go`: decomposed into focused functions.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/api -run Search`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
