# Tasks: C1-C4 Code Trace, Edge Provenance, and C3 Spec-Drift Precision

- [x] 1. Implement pure-Go C1-C4 code tracer, edge provenance, reverse resolver, and honest diagnostics in `internal/openspec/c4_trace.go` with hermetic unit tests in `internal/openspec/c4_trace_test.go`.
  - Support reading `openspec/architecture.yaml` and Go source files from a pinned Git revision (`git show <rev>:<path>` via native `git` exec with explicit argument slices and fail-closed ref/path validation) or working tree.
  - Enforce 4 distinct `EdgeEvidenceKind` types (`manifest_declaration`, `allowed_import`, `code_symbol`, `di_wiring`) on every edge.
  - Implement undeclared `container_id` handling (`ownership_declared: false`, `"принадлежность не объявлена"`) and `used_by_containers` with provenance basis.
  - Cover the mandatory `GET /specs/{slug}` scenario (`CTX` -> `ctx-hub` -> `api` -> `handleGetSpecHTML`, `GetSpecByRepoSlug` interface + `pgStore` DI wiring in `cmd/ctx-serve/main.go` + `(*PGStore).GetSpecByRepoSlug` + separate `allowed_import` `api -> store`) and reverse lookup from `handleGetSpecHTML` and `PGStore.GetSpecByRepoSlug`.
  - Verify with `go test -race -v -run "TestTraceC1ToC4|TestReverseResolveC4" ./internal/openspec` using hermetic `t.TempDir()` Git repositories (never touching host `~/.ctx` or `.worktrees/`).

- [x] 2. Extend spec-drift detection in `internal/openspec/spec_drift.go` with manifest-aware `DetectSpecDriftWithManifest` (`C3Component.Packages <-> C3Component.Specs`) and add unit tests in `internal/openspec/spec_drift_test.go`.
  - Map changed production files to `C3Component` via `componentMatchesPkg`; require companion updates to a declared slug in `C3Component.Specs` when non-empty, and preserve backward compatibility when `specs[]` is empty or `manifest == nil`.
  - Verify with `go test -race -v -run TestDetectSpecDrift ./internal/openspec`.

- [x] 3. Implement Huma v2 endpoints (`GET /api/v1/architecture/trace`, `GET /api/v1/architecture/reverse`) and escaped pure-Go HTMX fragment (`GET /api/v1/architecture/trace/fragment`) in `internal/api/routes_c4_trace.go`, connect `registerC4TraceRoutes(api, deps)` in `internal/api/routes_audit.go`, and add hermetic tests in `internal/api/routes_c4_trace_test.go`.
  - Enforce authentication (`401`), input/ref/path validation (`422`), safe HTML escaping with zero inline `style=""` and `Cache-Control: no-store` on the HTMX fragment, and honest diagnostics when `rev`, `repo`, `route`, or `symbol` is unavailable.
  - Verify with `go test -race -v -run TestC4TraceRoutes ./internal/api` using hermetic `t.TempDir()` fixtures.

- [x] 4. Run full verification gates and confirm zero boundary or regression issues.
  - Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate --dir .`).
  - Run `ctx agent arch check --dir .` and confirm `c3_status: passed` and `openspec` remains a leaf component.
