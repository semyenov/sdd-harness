# Proposal: ThreadService Extraction and ContextPack Assemble Decomposition

## Why

1. `internal/api/thread_page_view.go` contains a 471-line `buildTaskThreadView` function that mixes HTTP view mapping with store queries (task, workflow, messages, action pages, leases, handoffs, actors, pinned materials). Extracting a `ThreadService` with a narrow `ThreadStore` port into `internal/service/` continues decoupling `internal/api` from `store.Repository`.
2. `internal/contextpack/pack.go` contains a 469-line `Assemble` function that combines budget/query normalization, candidate retrieval, deduplication/scoring, and U-shaped packing in a single function. Decomposing it into focused stage helpers in `internal/contextpack/pack_stages.go` improves readability and testability.

## What Changes

1. **ThreadService (`internal/service/thread_service.go`)**:
   - Define a narrow `ThreadStore` interface and `ThreadService.LoadThreadBundle` to batch-load task, workflow, messages, action pages, active leases, handoffs, and actors.
   - Delegate data loading in `internal/api/thread_page_view.go` to `service.NewThreadService(repo)`.
   - Add unit tests in `internal/service/thread_service_test.go`.
2. **ContextPack Assemble stages (`internal/contextpack/pack_stages.go`)**:
   - Split `Assemble` in `internal/contextpack/pack.go` into focused, cohesive stage helpers in `internal/contextpack/pack_stages.go` with 100% identical assembly and U-shaped ordering behavior.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical HTTP/UI thread rendering and ContextPack U-shaped output.
  - Keep pure Go 1.26+ stack, zero C3 architecture violations.
  - Pass `go vet ./...`, `go test -race ./internal/service/... ./internal/api/... ./internal/contextpack/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Any change to HTTP routes, OpenAPI schema, or ContextPack output contract.
- **Never:**
  - Weaken, skip, or delete existing tests.

## Non-Goals

- Changing `store.Repository` (already split into domain ports in `internal/store/interface.go`).
- Changing `internal/ctxclient` (can be done in a separate follow-up).
