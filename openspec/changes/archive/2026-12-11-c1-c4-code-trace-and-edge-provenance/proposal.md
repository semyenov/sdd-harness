---
wave: 3
owned_paths:
  - internal/openspec/c4_trace.go
  - internal/openspec/c4_trace_test.go
  - internal/openspec/spec_drift.go
  - internal/openspec/spec_drift_test.go
  - internal/api/routes_c4_trace.go
  - internal/api/routes_c4_trace_test.go
  - internal/api/routes_audit.go
---
# Proposal: C1-C4 Code Trace, Edge Provenance, and C3 Spec-Drift Precision

## Why

Approved team decision `39556801` (`SDD-100`: "Показывать путь от системы до кода и основание каждой связи C1-C4") addresses a core architecture legibility gap in CTX:

1. Today `openspec/architecture.yaml` describes C1 context, C2 containers, and C3 component package/import rules, but engineers opening CTX architecture cannot trace an end-to-end request path down to exact C4 Go files, lines, and symbols at a pinned Git revision, nor jump back from code (`file:line` or symbol) to its C3 component, C2 container, and repository.
2. Architectural graphs easily blur distinct kinds of evidence -- confusing an allowed import (`allowed_imports`) with an actual call, or hiding how an interface call (`deps.Repo.GetSpecByRepoSlug`) is wired to a concrete implementation (`(*store.PGStore).GetSpecByRepoSlug`) at startup (`cmd/ctx-serve/main.go`).
3. Many C3 components in `openspec/architecture.yaml` (including shared libraries) do not declare `container_id`. Presenting them as owned by a single container is misleading; the tracer must distinguish declared ownership from multi-container usage and report unavailable Git revisions or missing symbols honestly without guessing.
4. `openspec.DetectSpecDrift` currently checks only whether any file under `openspec/specs/` or `openspec/changes/` changed alongside production code, ignoring `C3Component.Packages <-> C3Component.Specs` mappings already supported by `openspec/architecture.yaml`.

## What Changes

1. **Pure-Go C1-C4 Code Tracer & Edge Provenance (`internal/openspec/c4_trace.go`, `internal/openspec/c4_trace_test.go`):**
   - Implement a deterministic pure-Go tracer (`go/parser`, `go/ast`, `go/token`, and native `git` via `os/exec` with explicit argument slices) that resolves vertical C1 -> C2 -> C3 -> C4 paths and horizontal interactions at a specified Git revision (`git show <rev>:<path>`) or working tree, plus reverse resolution from `file[:line]` or `symbol` back to `repo_id`, C3 component, C2 container(s), C1 system, and component `specs[]`.
   - Enforce strict separation of 4 `EdgeEvidenceKind` types on every edge: `manifest_declaration`, `allowed_import`, `code_symbol`, and `di_wiring`.
   - Distinguish declared container ownership (`ownership_declared: true`) from undeclared ownership (`ownership_declared: false`, "принадлежность не объявлена") with `used_by_containers` and explicit evidence basis.
   - Return structured, honest diagnostics for unavailable Git revisions, missing routes/symbols, or missing DI wiring without fabricating edges.
   - Deliver and verify the mandatory first end-to-end Go acceptance scenario (`39556801`): `GET /specs/{slug}` from `CTX (C1)` -> `ctx-hub (C2)` -> `api (C3)` -> `handleGetSpecHTML`, then `GetSpecByRepoSlug` split into 3 distinct call/wiring evidences (interface method, `pgStore` DI wiring in `cmd/ctx-serve/main.go`, concrete `(*PGStore).GetSpecByRepoSlug`) plus a separately labeled `allowed_import` (`api -> store`), and symmetric reverse lookup.
2. **C3-Aware Spec Drift Detection (`internal/openspec/spec_drift.go`, `internal/openspec/spec_drift_test.go`):**
   - Extend `internal/openspec/spec_drift.go` with manifest-aware drift detection (`DetectSpecDriftWithManifest`) that maps changed production code files to `C3Component.Packages` and, when `C3Component.Specs` is non-empty, requires a companion update to one of those mapped spec slugs while preserving full backward compatibility when `specs[]` is empty or no manifest is provided.
3. **Huma v2 REST API & Pure-Go HTMX Fragment (`internal/api/routes_c4_trace.go`, `internal/api/routes_c4_trace_test.go`, `internal/api/routes_audit.go`):**
   - Add authenticated read-only endpoints `GET /api/v1/architecture/trace`, `GET /api/v1/architecture/reverse`, and pure-Go escaped HTMX HTML fragment `GET /api/v1/architecture/trace/fragment`.
   - Connect `registerC4TraceRoutes(api, deps)` via a single registration call inside `internal/api/routes_audit.go` to avoid merge conflicts with parallel Wave 1 changes to `internal/api/server.go`.

## Boundaries & Constraints

- **Always:** Pure Go 1.26+ (single `go.mod`, zero Node.js/Python/TypeScript/external binaries other than native `git` via `os/exec` with explicit argument slices). Preserve C3 leaf boundary of `internal/openspec` (`openspec/architecture.yaml`) and OpenViking AGPL-3.0 boundary (no writes to `viking://resources/`). Keep all tests hermetic (`t.TempDir()`, `CTX_HOME`, `HOME`).
- **File Scope:** Restrict modifications strictly to `internal/openspec/c4_trace.go`, `internal/openspec/c4_trace_test.go`, `internal/openspec/spec_drift.go`, `internal/openspec/spec_drift_test.go`, `internal/api/routes_c4_trace.go`, `internal/api/routes_c4_trace_test.go`, and the 1-line route hook in `internal/api/routes_audit.go`.
- **Never:** Modify `openspec/architecture.yaml`, `internal/api/server.go`, `internal/api/architecture_*.go`, `internal/api/specs_page.go`, `internal/api/repos_api.go`, `internal/api/tasks.go`, `internal/api/decision_actions.go`, `internal/store/*`, or `internal/service/*`. Never fabricate edges or line numbers on missing revisions/symbols, and never log secrets or PII.

## Non-Goals

- Multi-language call graphs (JVM, TypeScript, Python, Rust) -- per acceptance criterion 4 of decision `39556801`, release 1 is intentionally scoped to read-only Go tracing.
- Adding a new blocking C4 trace fitness gate to `ctx check` or daemon stop-gates (requires separate justification per decision `39556801`).
- Populating `container_id` or `specs` fields inside `openspec/architecture.yaml` or modifying `/architecture` full-page templates (handled in separate waves).
- Persisting C4 trace snapshots in PostgreSQL 17 or adding database migrations.
