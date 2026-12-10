# Proposal: C4 Multi-Language C3 Import Boundary Checking via gotreesitter

## Why

Currently, `CheckArchitecture` in `internal/openspec/arch_fitness.go` only enforces C3 component boundaries (`allowed_imports`, `uncovered_package`, `overlapping_component`) and `max_file_lines` legibility checks for repositories with `stack: go`. For all non-Go stacks (`jvm`, `ts`, `python`, `rust`), `CheckArchitecture` immediately returns `c3_status: skipped_non_go`, leaving polyglot and non-Go repositories without automated architectural boundary enforcement despite `openspec/architecture.yaml` already supporting C3 component definitions and `internal/openspec/discover_ast_treesitter.go` already bundling pure-Go MIT-licensed Tree-sitter grammars for Java, TypeScript/JavaScript, Python, Kotlin, and Rust.

Additionally, `treeSitterCollector.collectFile` in `internal/openspec/discover_ast_treesitter.go` currently drops files when `len(syms) == 0`. Entrypoint files, glue modules, or files with only private helpers and imports (for example `main.py`, `index.ts`, `Main.java`, `lib.rs` re-exports) still carry cross-component imports that must be checked against C3 boundaries.

## What Changes

1. **Preserve imports in `gotreesitter` collection and add language-aware import resolution** (`internal/openspec/discover_ast_treesitter.go`):
   - Keep file-level imports even when `len(syms) == 0`, so files without exported symbols still participate in C3 boundary analysis.
   - Provide deterministic import resolution helpers for Java, TypeScript/JavaScript, Python, Kotlin, and Rust that map raw AST import strings (relative paths, dotted package/module paths, `crate::`/`super::`/`self::` paths) to repository-relative package directories.

2. **Multi-language C3 boundary and legibility checker** (`internal/openspec/arch_fitness_multilang.go`, new file):
   - Implement `checkMultilangC3Boundaries` for stacks `jvm` (Java/Kotlin), `ts` (TypeScript/JavaScript/TSX/JSX), `python`, and `rust`.
   - Walk repository source files (respecting `.ctxignore` and standard skip directories like `.git`, `node_modules`, `target`, `build`, `dist`, `.venv`, `__pycache__`, excluding test files).
   - Map each discovered package directory to C3 components in `openspec/architecture.yaml` using `componentMatchesPkg`, enforcing `uncovered_package` and `overlapping_component` according to `fitness.orphan_mode` (`error`, `warning`, `off`).
   - Check cross-component imports against `allowed_imports`, emitting `forbidden_import` violations deterministically sorted by rule, package, and forbidden import.
   - Count lines of non-test source files for the active stack and emit `file_line_budget` warnings when a file exceeds `fitness.max_file_lines` (default `1200`), populating `ArchitectureCheckReport.Legibility`.

3. **Minimal stack dispatcher in `CheckArchitecture`** (`internal/openspec/arch_fitness.go`):
   - Dispatch `stack: go` to `checkGoC3Boundaries` + `checkAgentLegibility` (unchanged).
   - Dispatch `stack: jvm | ts | python | rust` to `checkMultilangC3Boundaries` + multi-language legibility check, returning `c3_status: passed` or `c3_status: failed`.
   - Keep `c3_status: skipped_non_go` only for non-code stacks (`infra`, `docs`) or unsupported stacks.

## Non-Goals

- No external language toolchains (`javac`, `tsc`, `mypy`, `cargo`) are invoked; all parsing runs in-process via pure-Go `gotreesitter` (`CGO_ENABLED=0`).
- Transitive external dependency closure (`stdlib_only`) is not required for non-Go stacks in this change; `stdlib_only` remains Go-specific via `go list -deps`.
- `tsconfig.json` custom path aliases, Maven/Gradle multi-module classpath resolution, and Cargo workspace external crate resolution are out of scope; only intra-repository imports resolvable from repository layout are checked.

## Impact

- Enables `ctx agent arch check` and CI gates to enforce C3 architectural boundaries and file line budgets on Java, Kotlin, TypeScript/JS, Python, and Rust repositories.
- Keeps strict isolation of `owned_paths` (`internal/openspec/discover_ast_treesitter.go`, `internal/openspec/arch_fitness_multilang.go`, minimal dispatcher in `internal/openspec/arch_fitness.go`).
