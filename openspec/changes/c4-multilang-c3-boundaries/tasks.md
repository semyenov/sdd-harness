# Tasks: C4 Multi-Language C3 Import Boundary Checking via gotreesitter

## 1. Tree-sitter Import Retention & Resolution (`internal/openspec/discover_ast_treesitter.go`)
- [ ] 1.1 Update `treeSitterCollector.collectFile` so files with `len(syms) == 0 && len(imports) > 0` are retained instead of dropped.
- [ ] 1.2 Add deterministic language-specific import resolution helpers for Java/Kotlin (`jvm`), TypeScript/JavaScript (`ts`), Python (`python`), and Rust (`rust`).
- [ ] 1.3 Ensure Rust `use_declaration` extraction handles grouped imports (`use crate::a::{X, Y}`) and aliases (`as ...`) cleanly.

## 2. Multi-Language C3 Boundary & Legibility Checker (`internal/openspec/arch_fitness_multilang.go`)
- [ ] 2.1 Implement stack-to-extensions mapping and repository file walker respecting `.ctxignore`, vendor/build exclusions, and test file exclusions.
- [ ] 2.2 Implement `checkMultilangC3Boundaries` supporting `allowed_imports` (`forbidden_import`), `uncovered_package`, and `overlapping_component` with `fitness.orphan_mode` (`error`, `warning`, `off`).
- [ ] 2.3 Implement multi-language `checkMultilangLegibility` counting source file lines against `fitness.max_file_lines` and emitting `file_line_budget` warnings.

## 3. Dispatcher Integration (`internal/openspec/arch_fitness.go`)
- [ ] 3.1 Replace the `m.Stack != "go"` early return in `CheckArchitecture` with a minimal stack switch dispatching `jvm`, `ts`, `python`, `rust` to the multi-language checker and keeping `skipped_non_go` for `infra`/`docs`/other stacks.

## 4. Automated Tests & Verification
- [ ] 4.1 Add hermetic unit tests in `internal/openspec/arch_fitness_multilang_test.go` covering every OpenSpec `Scenario:` (Java/Kotlin, TS/JS, Python, Rust, import-only files, `orphan_mode`, `overlapping_component`, `max_file_lines`, and `skipped_non_go` for `docs`/`infra`).
- [ ] 4.2 Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
