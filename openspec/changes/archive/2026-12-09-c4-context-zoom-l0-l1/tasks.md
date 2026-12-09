# Tasks: c4-context-zoom-l0-l1

## Phase 1: Implementation

- [x] **1.1 Implement pure C4 L0 and L1 renderers in `internal/openspec/c4_summary.go`**
  - Add `RenderC4L0Summary(m *ArchitectureManifest) string` and `RenderC4L1Overview(m *ArchitectureManifest) string` with deterministic sorting and nil safety.
- [x] **1.2 Embed C4 L0 summary in `internal/ctxclient/brief.go`**
  - Add `ArchL0Summary` to `BriefSummary`, load `openspec/architecture.yaml` in `BuildBrief` when present (skip without error when absent), and provide text formatting support.
- [x] **1.3 Embed C4 L1 architecture overview in `internal/contextpack/pack.go`**
  - Read registered repositories and dependencies from `store`, render C2 containers/contracts (`DRIFT` marker) and C3 components (`allowed_imports`, `stdlib_only`) without importing `internal/openspec`, and enforce `MaxBytes` budget.
- [x] **1.4 Add hermetic unit tests and run verification**
  - Add `internal/openspec/c4_summary_test.go`, `internal/ctxclient/c4_brief_test.go`, and `internal/contextpack/c4_pack_test.go` covering every scenario.
  - Run `gofmt -s -w`, `go vet ./...`, `go test -race`, `ctx agent arch check`, and `ctx agent spec validate`.
