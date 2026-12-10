# Design: C4 Multi-Language C3 Import Boundary Checking via gotreesitter

## Overview

This design extends `CheckArchitecture` (`internal/openspec/arch_fitness.go`) so that repositories declaring `stack: jvm`, `stack: ts`, `stack: python`, or `stack: rust` in `openspec/architecture.yaml` receive deterministic C3 boundary enforcement (`allowed_imports`, `uncovered_package`, `overlapping_component`) and `max_file_lines` legibility checks using the existing pure-Go `gotreesitter` AST infrastructure (`internal/openspec/discover_ast_treesitter.go`).

## Architecture and File Ownership

All changes are confined to:
1. `internal/openspec/discover_ast_treesitter.go` — import retention when `len(syms) == 0` and language-specific import resolution helpers.
2. `internal/openspec/arch_fitness_multilang.go` (new) — multi-language file discovery, package-to-component mapping, cross-component import verification, and multi-language line counting.
3. `internal/openspec/arch_fitness.go` — minimal stack dispatcher in `CheckArchitecture`.

Note on `stack: rust`: `validStacks` in `internal/openspec/architecture.go` currently lists `go`, `jvm`, `ts`, `python`, `infra`, `docs`. If `stack: rust` is used in `openspec/architecture.yaml`, `"rust": true` must also be accepted by `ValidateArchitecture` (handled either in a tiny follow-up or coordinated with `architecture.go` ownership).

## Component 1: Import Retention and Resolution (`discover_ast_treesitter.go`)

### Retaining imports when `len(syms) == 0`
In `treeSitterCollector.collectFile`:
- Previously: `if len(syms) == 0 { return }` skipped files that only had imports or private declarations.
- New behavior: `if len(syms) == 0 && len(imports) == 0 { return }`.
- When `len(syms) == 0 && len(imports) > 0`, the package accumulator `c.pkgs[key]` is still created/updated with `acc.imports`.
- Existing `DiscoverRepository` callers that only want packages with symbols remain backward-compatible because `SymbolGraph` construction can continue to work with `acc.seen` (or include import-only packages deterministically). For C3 checking, a dedicated helper `collectMultilangPackages(repoRoot, stack)` uses `treeSitterCollector` directly to obtain every package directory, its language, its package declaration (for JVM), its raw imports, and its file list.

### Language-Specific Import Resolution
Each language maps a raw import string extracted by `gotreesitter` into zero or more candidate repository-relative package directories (slash-separated, matching `C3Component.Packages` patterns):

1. **TypeScript / JavaScript (`stack: ts`, extensions `.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.cjs`)**:
   - Relative imports (`./...`, `../...`): resolved via `path.Clean(path.Join(srcDir, imp))`. If the resolved path matches a known source file (with or without extension, or `<dir>/index.<ext>`), its directory is the target package; if it matches a known package directory directly, that directory is used.
   - Non-relative bare specifiers (e.g. `react`, `lodash`, `@scope/pkg`): ignored as external packages unless they directly match a known repo-relative package directory.

2. **Python (`stack: python`, extension `.py`)**:
   - Relative imports starting with dots (`.` = `srcDir`, `..` = parent of `srcDir`, etc., e.g. `from ..domain import service`): strip leading dots to compute base directory, append dotted suffix converted to `/`.
   - Absolute dotted imports (e.g. `app.domain.models` or `src.app.domain`): convert `.` to `/`, check exact match or longest prefix match against known repository package directories (also checking common source root prefixes like `src/`).
   - Unmatched imports (stdlib like `os`, `sys`, or third-party packages) are ignored.

3. **Java / Kotlin (`stack: jvm`, extensions `.java`, `.kt`, `.kts`)**:
   - Each scanned file records its declared `package` (e.g. `com.example.orders.api`) alongside its directory (e.g. `src/main/java/com/example/orders/api`).
   - Build an index `jvmPkgToDir[declaredPkg] -> relDir` across all scanned JVM files.
   - For each raw import (e.g. `com.example.billing.InvoiceService` or `com.example.billing.*`):
     - Strip trailing `.*` if present.
     - Try exact match in `jvmPkgToDir`; if not found, strip the last `.Segment` (class/symbol name) and match again (and repeat for nested classes/static imports up to longest matching declared package).
   - External imports (`java.*`, `javax.*`, `kotlin.*`, third-party) do not match `jvmPkgToDir` and are ignored.

4. **Rust (`stack: rust`, extension `.rs`)**:
   - Strip braces/aliases/glob suffixes (`use crate::domain::{A, B}` -> expand or extract prefix `crate::domain`; `use super::utils::foo as bar` -> `super::utils::foo`).
   - `crate::a::b`: resolve relative to crate root (`src/` if present, else repo root) by converting `::` to `/` and matching longest known package directory (accounting for `mod.rs` / `<name>.rs`).
   - `super::...`: step up one directory from `srcDir` per `super::` prefix, then match remaining segments.
   - `self::...`: resolve relative to `srcDir`.
   - External crate imports (not starting with `crate::`, `super::`, `self::`) are ignored.

## Component 2: Multi-Language C3 Boundary & Legibility Checker (`arch_fitness_multilang.go`)

### Stack-to-Extensions Mapping
- `jvm`: `.java`, `.kt`, `.kts`
- `ts`: `.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.cjs`
- `python`: `.py`
- `rust`: `.rs`

### Directory Walking & Exclusions
- Walk `repoRoot` using `filepath.WalkDir`.
- Skip hidden/vendor/build directories: `.git`, `.worktrees`, `node_modules`, `vendor`, `target`, `build`, `dist`, `.venv`, `venv`, `__pycache__`, `.gradle`, `.idea`, `.next`.
- Respect `.ctxignore` via existing matcher if present.
- Exclude test files using existing `isTestFile(relPath)` conventions (`*Test.java`, `*Tests.java`, `*Test.kt`, `*.test.ts`, `*.spec.ts`, `test_*.py`, `*_test.py`, `*_test.rs`).

### Package-to-Component Mapping & Orphan Mode
- Each directory containing at least one non-test source file for the active stack is a candidate package `relDir`.
- Match `relDir` against `m.Components` using `componentMatchesPkg(comp, relDir)` (exact match or `prefix/...` match).
- `len(matched) == 0`:
  - `orphan_mode == "off"`: ignore.
  - `orphan_mode == "warning"`: emit `ArchitectureWarning{Rule: "uncovered_package", Package: relDir, ...}`.
  - `orphan_mode == "error"` (default): emit `ArchitectureViolation{Rule: "uncovered_package", Package: relDir, ...}`.
- `len(matched) > 1`:
  - Same `orphan_mode` handling for `overlapping_component` with sorted component IDs.

### Cross-Component Import Check
- For every mapped package `srcDir` belonging to `srcComp`:
  - Build `allowed` set containing `srcComp.ID` and every trimmed entry in `srcComp.AllowedImports`.
  - For each resolved target package `dstDir` that maps to `dstComp`:
    - If `!allowed[dstComp.ID] && !allowed[dstDir]`, emit `ArchitectureViolation{Rule: "forbidden_import", Component: srcComp.ID, Package: srcDir, ForbiddenImport: dstDir, Message: ...}`.
- Deduplicate violations per `(srcDir, dstDir)` and sort deterministically by `(Rule, Package, ForbiddenImport)`.

### Multi-Language Agent Legibility (`max_file_lines`)
- For each scanned non-test source file of the active stack, count lines (`bytes.Count(src, []byte{'\n'}) + 1` for non-empty files without trailing newline, or standard newline count).
- Populate `LegibilityReport{ThresholdLines: maxFileLines, ScannedFiles: n, OversizedFiles: ...}`.
- Emit `ArchitectureWarning{Rule: "file_line_budget", Path: relPath, ...}` for each file exceeding `maxFileLines`.
- Warnings do not fail `C3Status` (matching Go behavior).

## Component 3: Minimal Dispatcher (`arch_fitness.go`)

In `CheckArchitecture`:
- `case "go"`: existing `checkGoC3Boundaries` + `checkAgentLegibility`.
- `case "jvm", "ts", "python", "rust"`: `checkMultilangC3Boundaries` + `checkMultilangLegibility`.
- `default`: `rep.C3Status = C3StatusSkippedNonGo`.

## Testing Strategy

Unit tests in `internal/openspec/arch_fitness_multilang_test.go` using hermetic `t.TempDir()` fixtures for each stack:
1. Java + Kotlin (`jvm`): package declaration matching, wildcard and class imports, forbidden import violation, allowed import pass, import-only file (`len(syms) == 0`).
2. TypeScript / JavaScript (`ts`): relative imports (`./`, `../`), index resolution, external npm import ignored, forbidden import violation.
3. Python (`python`): relative (`from ..pkg import x`) and absolute (`from app.pkg import x`) imports, stdlib ignored, forbidden import violation.
4. Rust (`rust`): `crate::`, `super::`, `self::`, grouped `use crate::a::{X, Y}`, external crate ignored, forbidden import violation.
5. Policy tests: `uncovered_package` and `overlapping_component` under `orphan_mode` (`error`, `warning`, `off`), and `file_line_budget` warning when exceeding `fitness.max_file_lines`.
6. Non-code stacks (`infra`, `docs`) continue to return `skipped_non_go`.
