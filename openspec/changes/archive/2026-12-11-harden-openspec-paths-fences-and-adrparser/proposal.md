---
wave: 2
owned_paths:
  - internal/openspec/openspec.go
  - internal/openspec/project_scope.go
  - internal/openspec/ctxignore.go
  - internal/openspec/spec_audit.go
  - internal/openspec/invariant_spec.go
  - internal/openspec/tasks_registry.go
  - internal/openspec/c4_trace.go
  - internal/openspec/c4_trace_snapshot.go
  - internal/openspec/c4_trace_index.go
  - internal/openspec/c4_trace_graph.go
  - internal/adrparser/parser.go
  - internal/adrparser/parser_test.go
---
# Proposal: harden-openspec-paths-fences-and-adrparser

## Why

Several parsing, path-handling, and maintainability defects exist across `internal/openspec/` and `internal/adrparser/`:

1. `ValidateChange` and `ArchiveChange` construct change paths with `filepath.Join` without validating `changeName`, allowing path traversal (`..`, `/`, `\`), reserved names (`archive`, `.`), or control characters to escape `openspec/changes/`; `ChangeSpecBundle` only partially checks these inputs.
2. `matchGlobPath` in `internal/openspec/project_scope.go` treats `**` suffixes as literal string suffixes (`docs/**/*.md`, `**/*.bak` fail to match), while `matchGlobSegments` in `internal/openspec/ctxignore.go` and `matchSegments` in `internal/adrparser/parser.go` lack memoization and can suffer exponential backtracking on multi-`**` globs.
3. `GenerateTaskRegistryFromSpecs` (`tasks_registry.go`) does not skip fenced code blocks at all, and `countRequirementsAndScenarios` (`spec_audit.go`) plus `ParseSpecInvariants` (`invariant_spec.go`) use naive prefix toggles instead of CommonMark fence rules, breaking on nested 4-backtick fences and inline backtick lines.
4. `internal/openspec/c4_trace.go` has grown to 2,314 LOC, exceeding the project's `< 1000 LOC` file budget and hurting agent legibility.
5. `internal/adrparser/parser.go` has multiple brownfield parsing bugs: `strings.Index(rest, "\n---")` mishandles empty frontmatter (`---\n---`) and lines starting with `---foo`; Tier 2 metadata and link extraction do not skip fenced code blocks and allow later body tables/bullets to overwrite first-seen metadata; `reH1Num` matches incidental numbers such as `# Use PostgreSQL 17` causing false `number_drift` warnings; and `classifyEvidenceURL` misclassifies relative doc links (e.g. `./docs/email-notifications.md`, `./teams/core.md`) as external `email`/`chat` evidence.

## What Changes

- **openspec-governance (`internal/openspec/`)**:
  - Add shared `validateChangeName(name string) error` rejecting empty names, `"archive"`, `"."`, `".."`, `/`, `\`, and ASCII control characters (`< 0x20` or `0x7f`), enforced at the entry of `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle`.
  - Memoize `matchGlob` / `matchGlobSegments` in `ctxignore.go` with a `[2]int` DP cache and delegate `matchGlobPath` in `project_scope.go` to the shared memoized matcher.
  - Reuse CommonMark-compliant `parseFenceOpen` and `isFenceClose` (`openspec.go`) across `tasks_registry.go`, `spec_audit.go`, and `invariant_spec.go`.
- **god-files-decomposition (`internal/openspec/`)**:
  - Decompose `internal/openspec/c4_trace.go` (2,314 LOC) into four cohesive files (`c4_trace.go`, `c4_trace_snapshot.go`, `c4_trace_index.go`, `c4_trace_graph.go`) with zero public API or behavioral changes, keeping every file `< 1000 LOC` and every new/decomposed helper `<= 120 LOC`.
- **c4-architecture-and-multirepo (`internal/adrparser/`)**:
  - Parse YAML frontmatter line-by-line requiring an exact `---` closing line (including empty frontmatter `---\n---`).
  - Track CommonMark fenced code blocks in `parseKeyValueMetadata` and `extractLinks`, and preserve first-seen Tier 2 metadata (`Status`, `Scope`, `TicketKey`) against overwrites from later body tables/bullets.
  - Tighten `reH1Num` to require a leading number or explicit `ADR` prefix so incidental version numbers in H1 titles do not trigger false `number_drift`.
  - Require explicit external URL schemes (`http://`, `https://`, `mailto:`) in `classifyEvidenceURL`.
  - Memoize `matchSegments` with a `[2]int` DP cache against exponential multi-`**` backtracking.

## Boundaries & Constraints

- **Always:** Keep pure Go 1.26+ stdlib/existing module dependencies, maintain C3 boundaries in `openspec/architecture.yaml` (`openspec` remains a leaf component; `adrparser` only imports `contracts`), write hermetic unit tests (`t.TempDir()`), and verify with `go test -race`, `ctx agent spec validate`, `ctx agent arch check`, and `make check`.
- **Ask First:** Any public API signature change, new external dependency, or change outside the declared `owned_paths` requires explicit confirmation.
- **Never:** Edit files outside the owned paths, weaken existing assertions in `internal/openspec/` or `internal/adrparser/`, bypass SDD phase gates, or alter behavior of `TraceC1ToC4` / `ReverseResolveC4` during decomposition.

## Non-Goals

- Changing CLI flags, HTTP REST routes, database schema, or OpenViking sync behavior.
- Refactoring other packages outside `internal/openspec/` and `internal/adrparser/`.
- Adding new ADR link kinds or changing canonical ADR status taxonomy.
