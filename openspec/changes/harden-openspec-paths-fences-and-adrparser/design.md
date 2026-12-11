# Design: harden-openspec-paths-fences-and-adrparser

## Architecture

All changes stay strictly inside two existing pure-Go C3 components defined in `openspec/architecture.yaml`:

- **`openspec` (`internal/openspec`)** -- leaf component with zero internal package imports.
  - **Change-name security boundary (`openspec.go`)**: Introduce `validateChangeName(name string) error` as the single fail-closed gate called at the entry of `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle` before any `filepath.Join`, `os.ReadFile`, `os.ReadDir`, or `os.Rename` call. Invalid names (empty/whitespace-only, `"archive"`, `"."`, `".."`, containing `/` or `\`, or any byte `< 0x20` or `== 0x7f`) are rejected immediately without touching the filesystem.
  - **Shared polynomial glob matcher (`ctxignore.go`, `project_scope.go`)**: Replace unmemoized recursion in `matchGlobSegments` (`ctxignore.go`) with top-down memoization over `[2]int{patIdx, tgtIdx}` (`map[[2]int]bool` or flat slice DP), guaranteeing `O(len(pat) * len(tgt))` worst-case execution for arbitrary multi-`**` patterns. Update `matchGlobPath` (`project_scope.go`) to normalize slashes and delegate glob matching to `matchGlob` (preserving directory-prefix matching for bare directory patterns like `tmp/` or `tmp` and recursive `prefix/**` matching of `prefix` itself).
  - **CommonMark fence parity (`openspec.go`, `tasks_registry.go`, `spec_audit.go`, `invariant_spec.go`)**: Reuse `parseFenceOpen` and `isFenceClose` (`openspec.go`) via a small shared fence-state tracking helper so `GenerateTaskRegistryFromSpecs`, `countRequirementsAndScenarios`, and `ParseSpecInvariants` follow identical CommonMark rules: opening fence requires `>= 3` backticks or tildes (backtick info-strings must not contain backticks), and closing fence requires matching fence character, length `>= openLen`, and no trailing non-whitespace characters.
  - **C4 trace decomposition (`c4_trace*.go`)**: Split the 2,314-LOC monolith `c4_trace.go` into four cohesive files inside package `openspec` without modifying any exported type, constant, error, or function signature:
    - `c4_trace.go`: exported DTOs, constants, `ErrInvalidTraceInput`, input validation (`ValidateTraceGitRev`, `ValidateTraceRelPath`), and top-level entrypoints (`TraceC1ToC4`, `ReverseResolveC4` with decomposed helpers `<= 120 LOC`).
    - `c4_trace_snapshot.go`: `traceSnapshot`, diagnostic status mapping, worktree and Git revision snapshot loaders (`loadTraceSnapshot`, `loadWorktreeSnapshot`, `loadGitRevSnapshot`, `gitShowBlob`, `parseGoModModulePath`, `isTraceableGoFile`, `shortRev`).
    - `c4_trace_index.go`: Go AST index types (`parsedGoFile`, `goFuncDecl`, `goInterfaceDef`, `goRouteReg`, `goDIWiring`, `goTraceIndex`, `componentOwnership`) and declaration/route/DI indexing and lookup methods.
    - `c4_trace_graph.go`: `traceGraphBuilder` traversal, handler and injected interface call-chain tracing, and pure AST/route extraction helpers.
- **`adrparser` (`internal/adrparser`)** -- depends only on `internal/contracts` and `gopkg.in/yaml.v3`.
  - **Line-by-line frontmatter scanner (`parser.go`)**: Strip optional UTF-8 BOM, normalize `\r\n` to `\n`, require line 0 to be exact `---`, and scan line-by-line from index 1 for the first exact `---` closing line. Handle empty frontmatter (`---\n---`) as valid empty YAML metadata without consuming Markdown prose; reject non-exact lines such as `---foo` or `----` as closing delimiters.
  - **CommonMark fence tracker (`parser.go`)**: Add local CommonMark fence helpers (`parseFenceOpen`/`isFenceClose` matching the same spec without adding cross-package imports, keeping `adrparser` C3 boundaries intact) and apply them in both `parseKeyValueMetadata` and `extractLinks` so fenced code examples never emit metadata or links.
  - **First-seen Tier 2 metadata preservation (`parser.go`)**: Track per-field seen flags (`seenStatus`, `seenScope`, `seenTicket`) in `parseKeyValueMetadata` so the first Tier 2 declaration sets the field and later body tables or bullet lists never overwrite it (or emit duplicate `unknown_status` warnings).
  - **Tightened H1 ADR number detection (`parser.go`)**: Restrict `reH1Num` to `(?i)^(?:adr[-_\s#]*)?0*([0-9]+)\b|\badr[-_\s#]+0*([0-9]+)\b`, matching leading numbers or explicit `ADR` references while ignoring incidental numbers like `# Use PostgreSQL 17`.
  - **Strict external evidence scheme check (`parser.go`)**: Gate `classifyEvidenceURL` on `mailto:` (returning `"email"`) or `http://` / `https://` before matching `jira`, `confluence`, `email`, or `chat` indicators so relative Markdown paths never produce false `evidence_refs`.
  - **Memoized glob matcher (`parser.go`)**: Memoize `matchSegments` with a `[2]int` DP cache keyed by `(patIdx, nameIdx)`.

## Code Map

| Path | Role | Expected Change |
| --- | --- | --- |
| `internal/openspec/openspec.go` | OpenSpec validator, archiver, spec bundle, fence helpers | Add `validateChangeName(name string) error`; invoke at top of `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle`; optionally expose package-private fence tracker helper over `parseFenceOpen`/`isFenceClose`. |
| `internal/openspec/ctxignore.go` | `.ctxignore` parser and glob matcher | Memoize `matchGlob` / `matchGlobSegments` with `[2]int` DP cache. |
| `internal/openspec/project_scope.go` | Project scope and `archive_paths`/`ignore_paths` matcher | Replace broken `matchGlobPath` with delegation to shared memoized `matchGlob` while preserving directory-prefix matching. |
| `internal/openspec/tasks_registry.go` | `tasks.json` scenario generator | Track CommonMark fences via `parseFenceOpen`/`isFenceClose` in `GenerateTaskRegistryFromSpecs` to skip fenced scenarios. |
| `internal/openspec/spec_audit.go` | `openspec/specs/` capability audit | Replace naive fence prefix toggle in `countRequirementsAndScenarios` with `parseFenceOpen`/`isFenceClose`. |
| `internal/openspec/invariant_spec.go` | `#### Invariant:` block parser | Replace naive fence prefix toggle in `ParseSpecInvariants` with `parseFenceOpen`/`isFenceClose`. |
| `internal/openspec/c4_trace.go` | Public C4 trace types, validators, entrypoints | Retain public API and entrypoints (`< 1000 LOC`); decompose oversized helpers to `<= 120 LOC`. |
| `internal/openspec/c4_trace_snapshot.go` | New split file for worktree/Git snapshot loading | Move snapshot types and loaders from `c4_trace.go` (`< 1000 LOC`, helpers `<= 120 LOC`). |
| `internal/openspec/c4_trace_index.go` | New split file for Go AST indexing and lookups | Move `goTraceIndex` types and lookup/ownership methods from `c4_trace.go` (`< 1000 LOC`, helpers `<= 120 LOC`). |
| `internal/openspec/c4_trace_graph.go` | New split file for trace graph builder and AST helpers | Move `traceGraphBuilder` and AST/route helper functions from `c4_trace.go` (`< 1000 LOC`, helpers `<= 120 LOC`). |
| `internal/adrparser/parser.go` | Universal brownfield ADR discovery and parser | Harden frontmatter parsing, add CommonMark fence tracking, protect first-seen Tier 2 metadata, tighten `reH1Num`, enforce external URL schemes in `classifyEvidenceURL`, and memoize `matchSegments`. |
| `internal/adrparser/parser_test.go` | ADR parser unit tests | Add regression tests for empty/non-delimiter frontmatter, fenced metadata/links, body-table non-overwrite, incidental H1 numbers, relative doc links, and multi-`**` glob performance. |

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **Pass 1 (2026-12-11)**: `intent_gap=0, bad_spec=0, patch=3 (2 high, 6 medium grouped, 1 low/tests), defer=0, reject=0`
  - Patched `validateChangeName` (`strings.EqualFold` for `"archive"`, `unicode.IsControl` for C0/C1 controls), added `validateChangeDirNoSymlink` (`os.Lstat`) across `ValidateChange`/`ArchiveChange`/`ChangeSpecBundle`, and stripped UTF-8 BOM in `tasks_registry.go` and `invariant_spec.go`.
  - Patched `internal/adrparser/parser.go`: empty frontmatter falls through to Tier 2 without `malformed_frontmatter`, allowed trailing horizontal whitespace and `...` closing delimiter, returned BOM-stripped body on non-frontmatter/unclosed paths, made `extractH1` fence-aware, and fixed `seenScope` ordering to set only on valid `ADRScope`.
  - Replaced false-green tests and added regression coverage for flush-left `---foo`/`----`, pre-header/tilde fences, empty frontmatter + Tier 2, BOM-prefixed docs, fenced H1s, `| Scope | Details |` headers, column-0 inline backticks, case-variant `"Archive"`, and symlinked change directories.

## Verification Strategy

All tests MUST be hermetic (using `t.TempDir()`, never reading host `~/.ctx` or active `.worktrees/`).

### Scenario -> Test Mapping

| Capability | Scenario | Target Test |
| --- | --- | --- |
| `openspec-governance` | Path traversal and reserved change names are rejected | `internal/openspec`: `TestValidateChangeName_RejectsTraversalAndReserved` |
| `openspec-governance` | Control characters and empty change names are rejected | `internal/openspec`: `TestValidateChangeName_RejectsEmptyAndControlChars` |
| `openspec-governance` | Valid kebab-case change names are accepted | `internal/openspec`: `TestValidateChangeName_AcceptsValidNames` |
| `openspec-governance` | Project scope matches recursive wildcard globs accurately | `internal/openspec`: `TestMatchGlobPath_RecursiveWildcards` |
| `openspec-governance` | Multi-double-star globs complete in polynomial time without backtracking blowup | `internal/openspec`: `TestMatchGlob_MultiDoubleStarPolynomialTime` |
| `openspec-governance` | Task registry ignores scenarios inside fenced and nested code blocks | `internal/openspec`: `TestGenerateTaskRegistryFromSpecs_IgnoresFencedScenarios` |
| `openspec-governance` | Spec audit ignores requirements and scenarios inside nested 4-backtick fences | `internal/openspec`: `TestAuditSpecs_IgnoresNestedFourBacktickFences` |
| `openspec-governance` | Invariant parser ignores invariants inside nested 4-backtick fences | `internal/openspec`: `TestParseSpecInvariants_IgnoresNestedFourBacktickFences` |
| `god-files-decomposition` | All decomposed c4_trace files stay below 1000 lines and helpers stay within 120 lines | `internal/openspec`: `TestC4TraceFiles_LineBudgets` (AST/line check + `ctx agent arch check`) |
| `god-files-decomposition` | Full behavioral and architectural parity after c4_trace decomposition | `internal/openspec`: existing `c4_trace_test.go` suite + `ctx agent arch check --dir .` |
| `c4-architecture-and-multirepo` | Line-by-line YAML frontmatter handles empty blocks and ignores non-delimiter lines | `internal/adrparser`: `TestParseBytes_FrontmatterEmptyAndDelimiterExactness` |
| `c4-architecture-and-multirepo` | Fenced code blocks are skipped for Tier 2 metadata and link extraction | `internal/adrparser`: `TestParseBytes_SkipsFencedMetadataAndLinks` |
| `c4-architecture-and-multirepo` | Body tables and bullets do not overwrite first-seen Tier 2 metadata | `internal/adrparser`: `TestParseBytes_Tier2FirstSeenPreserved` |
| `c4-architecture-and-multirepo` | Incidental numbers in H1 headings do not trigger false number_drift warnings | `internal/adrparser`: `TestParseBytes_IncidentalH1NumbersNoFalseDrift` |
| `c4-architecture-and-multirepo` | Relative documentation links are excluded from external evidence_refs | `internal/adrparser`: `TestParseBytes_RelativeLinksNotClassifiedAsEvidence` |
| `c4-architecture-and-multirepo` | Multi-double-star ADR discovery globs run in polynomial time via DP memoization | `internal/adrparser`: `TestMatchGlob_MultiDoubleStarMemoized` |

### Verification Commands

- `go test -race ./internal/openspec/... ./internal/adrparser/...`
- `ctx agent spec validate --dir . --change harden-openspec-paths-fences-and-adrparser`
- `ctx agent arch check --dir .`
- `make check`
