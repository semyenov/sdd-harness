# Capability: openspec-governance

## ADDED Requirements

### Requirement: Change Name Path Traversal Guard
`internal/openspec/openspec.go` MUST provide a shared `validateChangeName(name string) error` helper that rejects empty or whitespace-only names, `"archive"`, `"."`, `".."`, names containing `/` or `\`, and names containing ASCII control characters (`< 0x20` or `0x7f`). `ValidateChange`, `ArchiveChange`, and `ChangeSpecBundle` MUST call `validateChangeName` before constructing filesystem paths or performing any filesystem read or rename operation.

#### Scenario: Path traversal and reserved change names are rejected
- **GIVEN** a repository root containing valid files in `openspec/changes/` and `openspec/specs/`
- **WHEN** `ValidateChange`, `ArchiveChange`, or `ChangeSpecBundle` is called with `changeName` set to `"../specs"`, `"archive"`, `"."`, `".."`, `"nested/change"`, or `"win\\change"`
- **THEN** `ValidateChange` returns a validation issue rejecting the invalid change name without reading outside `openspec/changes/`
- **AND** `ArchiveChange` returns an error without modifying or renaming any directory
- **AND** `ChangeSpecBundle` returns `("", "", false)`

#### Scenario: Control characters and empty change names are rejected
- **GIVEN** a repository root
- **WHEN** `ValidateChange`, `ArchiveChange`, or `ChangeSpecBundle` is called with `changeName` set to `""`, `"   "`, `"bad\x00name"`, `"bad\nname"`, or `"bad\x7fname"`
- **THEN** `validateChangeName` returns an error and all three entrypoints fail closed without touching the filesystem

#### Scenario: Valid kebab-case change names are accepted
- **GIVEN** a valid OpenSpec change directory `openspec/changes/feat-valid-1`
- **WHEN** `ValidateChange` and `ChangeSpecBundle` are called with `changeName = "feat-valid-1"`
- **THEN** `validateChangeName` returns `nil` and normal validation and spec bundling proceed

### Requirement: Shared Memoized Glob Matching for Project Scope and CtxIgnore
`matchGlob` in `internal/openspec/ctxignore.go` MUST memoize segment recursion over `(patIdx, tgtIdx)` using a `[2]int` DP cache so patterns containing multiple `**` segments execute in polynomial time without exponential backtracking. `matchGlobPath` in `internal/openspec/project_scope.go` MUST delegate glob matching to the shared memoized `matchGlob` so `archive_paths` and `ignore_paths` accurately match recursive wildcard globs (such as `docs/**/*.md`, `**/*.bak`, and multi-`**` patterns) while preserving directory-prefix matching for bare directory rules.

#### Scenario: Project scope matches recursive wildcard globs accurately
- **GIVEN** an OpenSpec `Config` with `ArchivePaths: ["docs/**/*.md", "a/**/b/**/*.txt"]` and `IgnorePaths: ["**/*.bak", "tmp/"]`
- **WHEN** `IsArchivedOrIgnoredPath` evaluates `"docs/guide/intro.md"`, `"docs/readme.md"`, `"a/x/y/b/z/notes.txt"`, `"nested/dir/cache.bak"`, `"tmp/file.go"`, and `"docs/guide/intro.txt"`
- **THEN** the first five paths return `true`
- **AND** `"docs/guide/intro.txt"` returns `false`

#### Scenario: Multi-double-star globs complete in polynomial time without backtracking blowup
- **GIVEN** a pattern with many consecutive `**` segments such as `"**/**/**/**/**/**/**/**/nonexistent.md"` and a deep non-matching target path of 30 segments
- **WHEN** `matchGlob` and `IsArchivedOrIgnoredPath` evaluate the pattern against the target path
- **THEN** both return `false` deterministically in polynomial time without hanging

### Requirement: CommonMark Fence Parity Across OpenSpec Markdown Scanners
`GenerateTaskRegistryFromSpecs` (`internal/openspec/tasks_registry.go`), `countRequirementsAndScenarios` (`internal/openspec/spec_audit.go`), and `ParseSpecInvariants` (`internal/openspec/invariant_spec.go`) MUST reuse the CommonMark-compliant `parseFenceOpen` and `isFenceClose` helpers from `internal/openspec/openspec.go` so headings inside fenced code blocks -- including backtick fences, tilde (`~~~`) fences, and inner 3-backtick blocks nested inside 4-backtick fences -- are ignored consistently, and single-line inline backtick spans do not open a fence.

#### Scenario: Task registry ignores scenarios inside fenced and nested code blocks
- **GIVEN** a change spec `specs/openspec-governance/spec.md` containing one real `#### Scenario: Real scenario` and fake `#### Scenario: Fake scenario` lines inside both a 3-backtick fence and a 4-backtick fence enclosing inner 3-backtick markers
- **WHEN** `GenerateTaskRegistryFromSpecs` generates `tasks.json`
- **THEN** the resulting `TaskRegistry.Scenarios` contains only `"Real scenario"` and excludes every fenced fake scenario

#### Scenario: Spec audit ignores requirements and scenarios inside nested 4-backtick fences
- **GIVEN** a capability spec containing 1 real requirement with 1 real scenario plus a 4-backtick fenced example containing inner 3-backtick fences and fake `### Requirement:` and `#### Scenario:` lines
- **WHEN** `AuditSpecs` scans the repository
- **THEN** the capability entry reports `Requirements == 1` and `Scenarios == 1`

#### Scenario: Invariant parser ignores invariants inside nested 4-backtick fences
- **GIVEN** OpenSpec Markdown containing 1 real `#### Invariant: Real invariant` and a fake `#### Invariant: Fenced invariant` inside a 4-backtick fence enclosing inner 3-backtick markers
- **WHEN** `ParseSpecInvariants` parses the Markdown
- **THEN** it returns exactly 1 invariant titled `"Real invariant"` and ignores the fenced invariant
