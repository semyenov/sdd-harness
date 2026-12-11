# Design: C1-C4 Code Trace, Edge Provenance, and C3 Spec-Drift Precision

## Architecture

### 1. Pure-Go C1-C4 Code Tracer & Edge Provenance (`internal/openspec/c4_trace.go`)

- **Data Ownership & Read-Only Source Access:**
  - The tracer operates strictly read-only against a local Git repository root (`repoRoot`) and an optional Git revision (`rev`).
  - When `rev` is provided (or resolved to `HEAD` in a Git repository), file reads use native `git` (`exec.CommandContext(ctx, "git", ...)` with explicit argument slices, never shell interpolation):
    - `git rev-parse --verify --quiet <rev>^{commit}` resolves and validates the revision to a canonical commit SHA.
    - `git ls-tree -r --name-only <rev>` lists repository files at `<rev>` so AST analysis stays consistent with the pinned revision.
    - `git show <rev>:<relpath>` loads `openspec/architecture.yaml` and `.go` files at `<rev>`.
  - When `rev` is explicitly `"WORKTREE"` (or when tracing a non-Git directory in unit tests with empty `rev`), files are read directly from disk under `repoRoot` with `git_rev: "WORKTREE"`.
  - **Ref & Path Safety (Fail-Closed):** Any `rev` starting with `-`, containing whitespace, NUL/control characters, `..`, `@{`, or invalid characters is rejected before invoking `git`. Any `file` path starting with `/`, containing `\\`, `..`, or control characters is rejected.
  - **OpenViking AGPL-3.0 Boundary:** The tracer never touches OpenViking or `viking://resources/`; it inspects only local Git trees/files and returns pure-Go structs.
  - **C3 Component Boundary Compliance:** `internal/openspec` is a leaf component in `openspec/architecture.yaml` (`allowed_imports: []`). `c4_trace.go` uses only Go standard library packages (`go/ast`, `go/parser`, `go/token`, `os/exec`, `path/filepath`, `sort`, `strings`, etc.) and existing helpers in package `openspec` (`ParseArchitecture`, `componentMatchesPkg`).

- **Typed Evidence Model (`EdgeEvidenceKind`):**
  Every edge in the trace graph carries a semantic verb (`relation`), direction (`from` -> `to`), and an explicit `evidence` payload with one of 4 strictly separated `EdgeEvidenceKind` constants:
  1. `manifest_declaration` (`"manifest_declaration"`): Declared structure in `openspec/architecture.yaml@<rev>` (e.g., C1 system contains C2 container, C2 container contains C3 component when `container_id` is declared, C2 `exposes` / `depends_on`).
  2. `allowed_import` (`"allowed_import"`): Declared static C3 -> C3 permission from `C3Component.AllowedImports` in `openspec/architecture.yaml@<rev>`. Carries an explicit human-readable note/label clarifying that an allowed import does not prove a runtime call during a specific request.
  3. `code_symbol` (`"code_symbol"`): Go AST fact extracted via `go/parser` + `go/ast` + `go/token` with exact `file`, `line`, `symbol`, and `git_rev` (route registration such as `r.Get("/specs/{slug}", ...)`, handler declaration `handleGetSpecHTML`, selector call `deps.Repo.GetSpecByRepoSlug`, interface method declaration `SpecProposalStore.GetSpecByRepoSlug` / `Repository`, concrete method declaration `(*PGStore).GetSpecByRepoSlug`).
  4. `di_wiring` (`"di_wiring"`): Startup/composition-root interface-to-implementation binding extracted via Go AST from `cmd/<entrypoint>/*.go` (e.g., `pgStore := store.NewPGStore(pool)` assigned to `api.Dependencies{Repo: pgStore}` in `cmd/ctx-serve/main.go`, recording the exact `file`, `line`, `symbol`, `interface_type`, `concrete_type`, and `git_rev`).

- **Container Ownership vs. Shared-Library Usage:**
  - Each C3 node exposes `ownership_declared bool`, `container_id string`, and `used_by_containers []ContainerUsage` (sorted deterministically by `container_id`).
  - If `C3Component.ContainerID != ""`, `ownership_declared` is `true` and a `manifest_declaration` edge `c2:<container_id> --contains--> c3:<component_id>` is emitted.
  - If `C3Component.ContainerID == ""`, `ownership_declared` is `false` (label/note: `"принадлежность не объявлена"`). Container usage (`used_by_containers`) is derived without claiming ownership by mapping `cmd/*` entrypoint components to declared C2 containers (e.g., `cmd/ctx-serve` -> `ctx-hub`, `cmd/ctx` -> `ctx`) and tracing direct/transitive Go imports (AST `import` specs) and `allowed_imports` to the C3 component, recording the exact basis (`evidence_kind`, `source_file`, `line`, `via_component`) for each container link.

- **Forward Trace (`TraceC1ToC4`) & Mandatory Acceptance Flow (`GET /specs/{slug}`):**
  - Accepts `C4TraceRequest{RepoRoot, RepoID, Route, Symbol, GitRev}`.
  - Resolves `Route` (e.g. `GET /specs/{slug}`) by scanning Go AST route registrations (`r.Get("/specs/{slug}", ...)` or `huma.Register` operations) to find the invoked handler symbol (`handleGetSpecHTML` in `internal/api/specs_page.go`).
  - Builds vertical hierarchy nodes and edges: `c1:<system>` -> `c2:<container>` -> `c3:<component>` -> `c4:<file>:<symbol>` (with `ownership_declared` and `used_by_containers` honest when `container_id` is absent).
  - Traces outbound interface calls inside the target handler (or directly from a requested `Symbol`, e.g., `handleGetSpecHTML` or `GetSpecByRepoSlug`):
    - Resolves `deps.Repo.GetSpecByRepoSlug(...)` to field `Dependencies.Repo` of type `store.Repository` -> embedded interface method `store.SpecProposalStore.GetSpecByRepoSlug` (`internal/store/interface.go:<line>`, `code_symbol`).
    - Scans `cmd/` composition roots for `api.Dependencies{Repo: <ident>}` and local constructors (`pgStore := store.NewPGStore(...)` -> `*store.PGStore`), emitting a `di_wiring` edge at `cmd/ctx-serve/main.go:<line>`.
    - Resolves the concrete method `func (s *PGStore) GetSpecByRepoSlug(...)` (`internal/store/multirepo_postgres.go:<line>`), emitting a `code_symbol` edge.
    - When `allowed_imports` of source C3 component (`api`) includes destination C3 component (`store`), emits a separate `allowed_import` edge `c3:api -> c3:store` backed by `openspec/architecture.yaml@<rev>` so all 4 evidence kinds remain clearly separated.

- **Reverse Resolution (`ReverseResolveC4`):**
  - Accepts `C4ReverseRequest{RepoRoot, RepoID, File, Line, Symbol, GitRev}`.
  - Locates the file (and symbol at `Line` or matching `Symbol` such as `handleGetSpecHTML` or `PGStore.GetSpecByRepoSlug`) at `GitRev` via Go AST.
  - Maps the file's relative package directory to its C3 component via `componentMatchesPkg`, returning `repo_id`, `git_rev`, C4 symbol metadata (`file`, `line`, `symbol`, `kind`), C3 component (`id`, `packages`, `specs`, `ownership_declared`, `container_id`, `used_by_containers`), C2 container(s), and C1 system.

- **Honest Diagnostics:**
  - Structured `TraceDiagnostic{Code, Severity, Target, GitRev, Message}` entries cover: `git_rev_unavailable`, `manifest_unavailable`, `non_go_stack_unsupported`, `route_not_found`, `symbol_not_found`, `file_not_found`, `component_unmapped`, `ownership_undeclared`, and `di_wiring_not_found`.
  - When a Git revision cannot be verified or a target route/symbol/file does not exist, the tracer returns a non-`ok` status (`rev_unavailable` or `not_found`) with explicit diagnostics and zero fabricated C4 nodes or call edges.

### 2. C3-Scoped Spec Drift Detection (`internal/openspec/spec_drift.go`)

- Keep `DetectSpecDrift(changedFiles []string, existingSpecs []string) SpecDriftReport` signature and behavior 100% unchanged for existing callers.
- Add `DetectSpecDriftWithManifest(changedFiles []string, existingSpecs []string, manifest *ArchitectureManifest) SpecDriftReport` and optional `ComponentDrift []ComponentSpecDrift` field (`json:"component_drift,omitempty"`) on `SpecDriftReport`:
  - Extract changed spec slugs from `changedFiles`:
    - `openspec/specs/<slug>/spec.md` (or files under `openspec/specs/<slug>/`) -> `<slug>`
    - `openspec/changes/<change>/specs/<slug>/spec.md` -> `<slug>`
  - For each changed production code file under `cmd/` or `internal/` (excluding `*_test.go`):
    - Compute its relative package directory (`filepath.Dir`, normalized with `/`).
    - Match against `manifest.Components` via `componentMatchesPkg`.
    - If matched and `len(comp.Specs) > 0`: the file is covered ONLY if at least one slug in `comp.Specs` appears in the changed spec slugs. Otherwise, add the file to `OrphanCodeFiles` and record a `ComponentSpecDrift{ComponentID, ExpectedSpecs, ChangedSpecs, OrphanFiles}` entry.
    - If `manifest == nil`, no component matches, or `len(comp.Specs) == 0`: preserve fallback behavior (covered if any spec file under `openspec/specs/` or `openspec/changes/` changed).

### 3. Huma v2 HTTP API & Pure-Go HTMX Fragment (`internal/api/routes_c4_trace.go`, `internal/api/routes_audit.go`)

- **Endpoints (all under `/api/v1/architecture/...`, protected by existing Huma auth middleware -> `401 Unauthorized` without valid token/cookie, read-only `GET` permitted for `viewer`, `member`, `admin`):**
  - `GET /api/v1/architecture/trace`
    - Query: `repo` (optional string), `route` (optional string, e.g. `GET /specs/{slug}`), `symbol` (optional string), `rev` (optional string, defaults to `HEAD`).
    - Validation: at least one of `route` or `symbol` is required (`422 Unprocessable Entity` if both empty or if `rev` is unsafe).
    - Response: JSON `C4TraceResult` (`repo_id`, `git_rev`, `status`, `nodes`, `edges`, `diagnostics`).
  - `GET /api/v1/architecture/reverse`
    - Query: `repo` (optional string), `file` (optional string), `line` (optional int >= 0), `symbol` (optional string), `rev` (optional string, defaults to `HEAD`).
    - Validation: at least one of `file` or `symbol` is required (`422 Unprocessable Entity` if both empty, or if `file` has traversal/absolute path, or `rev` is unsafe).
    - Response: JSON `C4ReverseResult` (`repo_id`, `git_rev`, `status`, `match`, `component`, `containers`, `c1`, `specs`, `diagnostics`).
  - `GET /api/v1/architecture/trace/fragment`
    - Query: same as `/api/v1/architecture/trace`.
    - Response: `*huma.StreamResponse` with `Content-Type: text/html; charset=utf-8` and `Cache-Control: no-store`, rendering a pure-Go escaped HTML fragment (`html.EscapeString`, zero inline `style=""`) showing vertical C1-C4 nodes, horizontal interactions with distinct provenance badges (`manifest_declaration`, `allowed_import`, `code_symbol`, `di_wiring`), undeclared ownership notes, and diagnostics.
- **Repository Checkout Resolution:**
  - Resolve `repoRoot` in order: (1) registered `git` source in `deps.Repo.ListSources(ctx)` whose `config.repo_name` (or manifest `repo_id` inside `config.local_path`) matches `repo`; (2) current process Git top-level directory (`git rev-parse --show-toplevel`) if its `openspec/architecture.yaml` matches `repo` (or when `repo` is omitted).
  - If no local Git checkout can be resolved for the requested `repo`, return `200 OK` with `status: "repo_unavailable"` and a structured `repo_source_unavailable` diagnostic (never guessing another repository's code).
- **Registration Hook Point (Zero Conflict with Wave 1 `server.go`):**
  - Define `registerC4TraceRoutes(api huma.API, deps Dependencies)` in `internal/api/routes_c4_trace.go`.
  - Call `registerC4TraceRoutes(api, deps)` inside `registerAdmissionAndAuditRoutes` in `internal/api/routes_audit.go` (1-line addition right next to `registerAuditExportRoute(api, deps)`). Wave 4 may optionally hoist this call into `internal/api/server.go`.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/openspec/c4_trace.go` | Pure-Go C1-C4 AST & Git-revision tracer, 4 `EdgeEvidenceKind` provenance model, shared-library ownership/usage resolver, reverse lookup, and honest diagnostics |
| `internal/openspec/c4_trace_test.go` | Hermetic Git-repo and real-repo unit tests for `GET /specs/{slug}` end-to-end trace, 3-way `GetSpecByRepoSlug` evidence + `allowed_import`, reverse lookup, undeclared `container_id`, missing rev/symbol, and ref/path safety |
| `internal/openspec/spec_drift.go` | `DetectSpecDriftWithManifest` (`C3Component.Packages <-> C3Component.Specs`) and backward-compatible `DetectSpecDrift` |
| `internal/openspec/spec_drift_test.go` | Unit tests for mapped component spec drift, unrelated spec rejection, empty `specs[]` fallback, and legacy compatibility |
| `internal/api/routes_c4_trace.go` | Huma v2 handlers for `GET /api/v1/architecture/trace`, `GET /api/v1/architecture/reverse`, and HTMX fragment `GET /api/v1/architecture/trace/fragment` with repo resolution and strict HTML escaping |
| `internal/api/routes_c4_trace_test.go` | Hermetic HTTP API tests covering auth (`401`), validation (`422`), forward/reverse trace JSON, HTMX fragment escaping/no-inline-style, and missing rev/repo diagnostics |
| `internal/api/routes_audit.go` | Single-line wiring call `registerC4TraceRoutes(api, deps)` inside `registerAdmissionAndAuditRoutes` |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| End-to-end `GET /specs/{slug}` trace (`CTX` -> `ctx-hub` -> `api` -> `handleGetSpecHTML`) at pinned Git rev | 1 | `go test -race -run TestTraceC1ToC4 ./internal/openspec` against both a hermetic temporary Git repo (`t.TempDir()`) and the live repo commit |
| `GetSpecByRepoSlug` 3 call/wiring evidences (interface, `pgStore` DI wiring in `cmd/ctx-serve/main.go`, `(*PGStore).GetSpecByRepoSlug`) + separate `allowed_import` | 1 | `go test -race -run TestTraceC1ToC4_GetSpecByRepoSlugEvidence ./internal/openspec` asserting distinct `EdgeEvidenceKind` values and exact `file:line@rev` |
| Reverse resolution from `handleGetSpecHTML` and `PGStore.GetSpecByRepoSlug` | 1 | `go test -race -run TestReverseResolveC4 ./internal/openspec` asserting `repo_id`, C3 component, `ownership_declared`, and `specs[]` |
| Shared library / undeclared `container_id` (`ownership_declared: false` + `used_by_containers` with basis) | 1 | `go test -race -run TestTraceC1ToC4_UndeclaredContainerOwnership ./internal/openspec` |
| Unavailable Git rev, missing route/symbol, unsafe ref/path rejection, non-Go stack notice | 1 | `go test -race -run TestTraceC1ToC4_DiagnosticsAndSafety ./internal/openspec` |
| C3-scoped `DetectSpecDriftWithManifest` & backward compatibility | 2 | `go test -race -run TestDetectSpecDrift ./internal/openspec` |
| Huma v2 `/api/v1/architecture/trace`, `/reverse`, `/trace/fragment` (auth, 422, JSON, escaped HTMX, diagnostics) | 3 | `go test -race -run TestC4TraceRoutes ./internal/api` |
| Full project verification & C3 architecture fitness | 4 | `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .` |

## Spec Change Log

- 2026-12-11. Regenerated `api/openapi.json` and `internal/hubclient/client_gen.go` via `make gen-hubclient` after registering the three Huma v2 `/api/v1/architecture/{trace,reverse,trace/fragment}` routes so `TestExportOpenAPI30` stays drift-free.

## Review Triage Log

- 2026-12-11. Blind Hunter self-review. `intent_gap=0`, `bad_spec=0`, `patch=5` (3 medium, 2 low), `defer=0`, `reject=0`.
  - Patched `ReverseResolveC4` (`internal/openspec/c4_trace.go`): when both `file` and `symbol` are provided and `symbol` is absent from that file, return `status=not_found` with `symbol_not_found` instead of silently falling back to a file-level match; added interface-method matching inside `matchInFile`.
  - Patched `loadWorktreeSnapshot` (`internal/openspec/c4_trace.go`): switched filesystem walk to Go `os.OpenRoot` + `fs.WalkDir(root.FS(), ...)` to eliminate symlink TOCTOU (`gosec G122`) and `nilerr` warnings.
  - Patched `loadGitRevSnapshot` (`internal/openspec/c4_trace.go`): switched `git ls-tree -r` to `git ls-tree -r -z` (NUL-delimited) to avoid octal escaping on non-ASCII paths and skipped generated `*_gen.go` files.
  - Patched `resolveTraceRepoRoot` (`internal/api/routes_c4_trace.go`): sorted `sources` by `Name` for deterministic repository resolution when `repo` query param is omitted.
  - Patched `c4_trace.go` formatting/style (`gofmt`, `perfsprint`, `staticcheck S1016`) and added regression tests for declared `container_id`, `di_wiring_not_found`, and `file + missing symbol`.
  - Note: untouched pre-existing `internal/api/wave_graph_svg.go:309` reports `gosec G702` under repo-wide `golangci-lint run ./internal/api/...`; left untouched per strict file boundaries (`--new-from-rev=HEAD` reports 0 issues).
