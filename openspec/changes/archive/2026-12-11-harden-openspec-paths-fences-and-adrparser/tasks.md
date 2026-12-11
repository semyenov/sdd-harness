# Tasks: harden-openspec-paths-fences-and-adrparser

## Phase 1: OpenSpec Path Guard, Glob Memoization, and CommonMark Fence Parity

- [x] **1.1 Add `validateChangeName` path traversal guard in `internal/openspec/openspec.go`**
  - Reject empty/whitespace-only names, `"archive"`, `"."`, `".."`, `/`, `\`, and control bytes (`< 0x20` or `0x7f`).
  - Call `validateChangeName` at the top of `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle` before filesystem access.
- [x] **1.2 Memoize `matchGlob` in `internal/openspec/ctxignore.go` and delegate `matchGlobPath` in `internal/openspec/project_scope.go`**
  - Add `[2]int` DP cache to `matchGlobSegments` for polynomial time on multi-`**` globs.
  - Update `matchGlobPath` to use shared `matchGlob` while preserving bare directory-prefix matching.
- [x] **1.3 Unify CommonMark fence tracking in `tasks_registry.go`, `spec_audit.go`, and `invariant_spec.go`**
  - Reuse `parseFenceOpen` and `isFenceClose` (`openspec.go`) in `GenerateTaskRegistryFromSpecs`, `countRequirementsAndScenarios`, and `ParseSpecInvariants`.
- [x] **1.4 Add hermetic unit tests in `internal/openspec/` and verify**
  - Cover traversal/control-char rejection, `docs/**/*.md` / `**/*.bak` / multi-`**` globs, and nested 4-backtick fences.
  - Verify: `go test -race ./internal/openspec/...`

## Phase 2: God-File Decomposition of `internal/openspec/c4_trace.go`

- [x] **2.1 Split `internal/openspec/c4_trace.go` into cohesive single-responsibility files**
  - Create `internal/openspec/c4_trace_snapshot.go`, `internal/openspec/c4_trace_index.go`, and `internal/openspec/c4_trace_graph.go`.
  - Keep exported symbols and runtime behavior identical; ensure every file is strictly `< 1000 LOC` and every new or decomposed helper is `<= 120 LOC`.
- [x] **2.2 Verify behavioral parity and file/helper line budgets**
  - Add or run line-budget check and existing `c4_trace_test.go` suite.
  - Verify: `go test -race ./internal/openspec/... && ctx agent arch check --dir .`

## Phase 3: ADR Parser Hardening (`internal/adrparser/`)

- [x] **3.1 Harden YAML frontmatter, fence tracking, Tier 2 precedence, H1 numbers, evidence URLs, and glob DP in `internal/adrparser/parser.go`**
  - Parse frontmatter line-by-line requiring exact `---` closing line (supporting empty `---\n---`).
  - Track CommonMark fences in `parseKeyValueMetadata` and `extractLinks`; preserve first-seen Tier 2 `Status`, `Scope`, and `TicketKey`.
  - Tighten `reH1Num` to leading number or explicit `ADR` prefix.
  - Require explicit `http://`, `https://`, or `mailto:` schemes in `classifyEvidenceURL`.
  - Memoize `matchSegments` with a `[2]int` DP cache.
- [x] **3.2 Add hermetic unit tests in `internal/adrparser/parser_test.go` and verify**
  - Cover all 6 ADR parser hardening scenarios using in-memory inputs / `t.TempDir()`.
  - Verify: `go test -race ./internal/adrparser/...`

## Phase 4: Full Verification

- [x] **4.1 Run full repository checks**
  - Run `ctx agent spec validate --dir . --change harden-openspec-paths-fences-and-adrparser`
  - Run `ctx agent arch check --dir .`
  - Run `make check`
