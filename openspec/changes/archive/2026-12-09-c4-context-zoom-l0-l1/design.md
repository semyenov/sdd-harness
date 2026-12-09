# Design: c4-context-zoom-l0-l1

## Architecture

This change introduces two progressive C4 zoom levels aligned with the existing C3 component boundaries in `openspec/architecture.yaml`:

1. **Pure C4 Renderers (`internal/openspec/c4_summary.go`)**
   - `RenderC4L0Summary(m *ArchitectureManifest) string`: returns empty string for `nil` manifest. Renders system identity (`c1.system` fallback `display_name` fallback `repo_id`), `repo_id`, `kind/stack`, sorted external actors and external systems, and sorted C2 containers (`id (kind/stack)`) with their exposed contract slugs. Target budget: ~80-120 tokens.
   - `RenderC4L1Overview(m *ArchitectureManifest) string`: returns empty string for `nil` manifest. Renders C2 containers with `exposes` and `depends_on`, repo-level contracts if declared, and sorted C3 components with sorted `packages`, `allowed_imports`, and `stdlib_only` markers. Target budget: ~300-500 tokens.
   - All slices are copied and sorted before rendering to guarantee byte-for-byte determinism regardless of input order.

2. **Brief C4 L0 Integration (`internal/ctxclient/brief.go`)**
   - Extend `BriefSummary` with `ArchL0Summary string` (`json:"arch_l0_summary,omitempty"`).
   - In `BuildBrief`, attempt `openspec.LoadArchitecture(absDir)`. If present and valid, populate `ArchL0Summary = openspec.RenderC4L0Summary(m)`. If absent or unreadable, skip without error.
   - Add `(b *BriefSummary) FormatArchL0Text() string` helper so callers rendering text briefs can include the C4 L0 block consistently.

3. **ContextPack C4 L1 Integration (`internal/contextpack/pack.go`)**
   - `internal/contextpack` is restricted by C3 rules to `allowed_imports: [contracts, openviking, store]`. It MUST NOT import `internal/openspec`.
   - Extend `Response` with `ArchitectureOverview string` (`json:"architecture_overview,omitempty"`).
   - Define lightweight unexported JSON DTOs inside `internal/contextpack/pack.go` to unmarshal `RepositoryRecord.ArchitectureJSON`.
   - In `Assemble`, when `repo != nil`, call `repo.ListRepositories(ctx)` and for each repository (sorted by `RepoID`) call `repo.ListRepoDependencies(ctx, rec.RepoID)`.
   - Render a compact deterministic C4 L1 overview covering C2 containers (`exposes`, `depends_on`), store dependencies with `DRIFT` marker when `dep.Drifted` is true, and C3 components with `packages`, `allowed_imports`, and `stdlib_only`.
   - Respect `MaxBytes`: compute `remaining := maxBytes - out.TotalBytes`; if `remaining < 64`, omit the overview; if `len(overview) > remaining`, truncate via `truncateUTF8(overview, remaining)`. Add `len(out.ArchitectureOverview)` to `out.TotalBytes`.

## Code Map

- `internal/openspec/c4_summary.go` -- pure deterministic `RenderC4L0Summary` and `RenderC4L1Overview` functions.
- `internal/openspec/c4_summary_test.go` -- unit tests for L0 compactness, L1 C2/C3 coverage, nil handling, and determinism.
- `internal/ctxclient/brief.go` -- `ArchL0Summary` field on `BriefSummary`, best-effort loading in `BuildBrief`, and text formatting helper.
- `internal/ctxclient/c4_brief_test.go` -- hermetic tests for `BuildBrief` with and without `openspec/architecture.yaml`.
- `internal/contextpack/pack.go` -- `ArchitectureOverview` field on `Response` and C4 L1 assembly from `store` within `MaxBytes` budget.
- `internal/contextpack/c4_pack_test.go` -- hermetic tests for `Assemble` with registered repositories, `DRIFT` dependencies, C3 component boundaries, and `MaxBytes` truncation/enforcement.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/openspec/... ./internal/ctxclient/... ./internal/contextpack/...`
- `ctx agent arch check --dir <worktree>` (verify `violations=0`, confirming `internal/contextpack` does not import `internal/openspec`)
- `ctx agent spec validate --dir <worktree> --change c4-context-zoom-l0-l1`
