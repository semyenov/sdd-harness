# Proposal: Decompose UI Global Search Handler (internal/api/ui_search.go)

## Why

`registerUISearchRoutes` in `internal/api/ui_search.go` is a 454-line inline anonymous closure inside `huma.Register`, mixing input normalization, top-priority inbox resolution, exact search across entities, and semantic search aggregation. Extracting cohesive helpers makes route registration trivial and the search pipeline easier to read and test.

## What Changes

1. Extract `normalizeUISearchParams`, `resolveNextInboxSearchItem`, and `handleUISearch` from `registerUISearchRoutes` in `internal/api/ui_search.go`.
2. Keep `registerUISearchRoutes` as a concise route registration function (~10 LOC) with 100% identical HTTP/OpenAPI behavior.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical `/api/v1/ui/search` OpenAPI schema, ACL checks, and response payloads.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/api -run Search`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Any change to `UISearchInput`, `UISearchOutput`, or search ranking.
- **Never:**
  - Weaken, skip, or delete existing search tests.

## Non-Goals

- Changing semantic search scoring or OpenViking integration.
