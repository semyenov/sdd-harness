# Design: ThreadService Extraction and ContextPack Assemble Decomposition

## Architecture

- **ThreadService (`internal/service/thread_service.go`)**:
  - `ThreadStore` narrow interface (subset of `store.Repository`) for loading a task thread bundle.
  - `ThreadBundle` struct carrying `Task`, `Workflow`, `Messages`, `ActionPages`, `Leases`, `Handoffs`, `Actors`, and `PinnedMaterials`.
  - `internal/api/thread_page_view.go` calls `service.NewThreadService(repo).LoadThreadBundle(...)` and focuses on view-model projection.
- **ContextPack (`internal/contextpack/pack_stages.go`)**:
  - Extract cohesive stage helpers from `Assemble` in `internal/contextpack/pack.go` while keeping `Assemble` as a clear top-level pipeline orchestrator.
- **C3 Boundaries**:
  - `internal/api` -> `internal/service`, `internal/contextpack` internal refactor; 0 new cross-package edges.

## Code Map

- `internal/service/thread_service.go`: narrow `ThreadStore` and `ThreadService.LoadThreadBundle`.
- `internal/service/thread_service_test.go`: unit tests for `ThreadService`.
- `internal/api/thread_page_view.go`: delegate bundle loading to `ThreadService`.
- `internal/contextpack/pack.go`: concise top-level `Assemble` orchestrator.
- `internal/contextpack/pack_stages.go`: extracted stage helpers from `Assemble`.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/service/... ./internal/api/... ./internal/contextpack/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
