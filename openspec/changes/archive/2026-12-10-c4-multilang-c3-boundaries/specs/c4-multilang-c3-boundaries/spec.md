# Specification: Multi-Language C3 Import Boundary Checking via gotreesitter

## ADDED Requirements

### Requirement: Preserve imports for symbol-less files in Tree-sitter collection

`treeSitterCollector` SHALL retain extracted imports for supported non-Go source files even when the file declares zero public symbols (`len(syms) == 0`), so that entrypoint and glue files participate in C3 import boundary analysis.

#### Scenario: Import-only file is retained for C3 boundary checking
- GIVEN a TypeScript or Python repository containing a file with zero exported public symbols that imports from a forbidden C3 component
- WHEN `CheckArchitecture` runs on the repository
- THEN the file's imports are extracted and evaluated against `openspec/architecture.yaml`
- AND `Violations` contains a `forbidden_import` entry for that package

### Requirement: Multi-language C3 import boundary enforcement

`CheckArchitecture` SHALL enforce C3 component import boundaries (`allowed_imports`) for repositories with `stack` set to `jvm`, `ts`, `python`, or `rust` using pure-Go `gotreesitter` parsing and language-specific intra-repository import resolution, returning `c3_status: passed` or `c3_status: failed` instead of `skipped_non_go`.

#### Scenario: JVM (Java and Kotlin) forbidden cross-component import is detected
- GIVEN a repository with `stack: jvm` and C3 components `api` (`src/main/java/com/acme/api/...`, `allowed_imports: [domain]`), `domain` (`src/main/java/com/acme/domain/...`), and `storage` (`src/main/java/com/acme/storage/...`)
- AND a Java or Kotlin file in `src/main/java/com/acme/api` imports a class or package from `com.acme.storage`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/main/java/com/acme/api` to `src/main/java/com/acme/storage`

#### Scenario: TypeScript/JavaScript relative import boundary check
- GIVEN a repository with `stack: ts` and C3 components `ui` (`src/ui/...`, `allowed_imports: [shared]`), `shared` (`src/shared/...`), and `server` (`src/server/...`)
- AND a file in `src/ui` imports `../server/db` while also importing an external package `react`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/ui` to `src/server`
- AND the external `react` import does not produce a violation

#### Scenario: Python relative and absolute import boundary check
- GIVEN a repository with `stack: python` and C3 components `web` (`app/web/...`, `allowed_imports: [core]`), `core` (`app/core/...`), and `db` (`app/db/...`)
- AND a file in `app/web` imports `from app.db import repo` or `from ..db import repo` while also importing stdlib `os`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `app/web` to `app/db`
- AND stdlib `os` does not produce a violation

#### Scenario: Rust crate and relative import boundary check
- GIVEN a repository with `stack: rust` and C3 components `api` (`src/api/...`, `allowed_imports: [domain]`), `domain` (`src/domain/...`), and `store` (`src/store/...`)
- AND a file in `src/api` contains `use crate::store::Repo;` or `use super::store::Repo;`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed`
- AND `Violations` contains a `forbidden_import` entry from `src/api` to `src/store`

#### Scenario: Allowed cross-component imports pass C3 check
- GIVEN a repository with `stack` in `jvm`, `ts`, `python`, or `rust` where all intra-repository imports stay within each component's `allowed_imports`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `passed`
- AND `Violations` is empty
- AND `CheckedPackages` reflects the number of scanned language packages

### Requirement: Multi-language orphan and overlapping component detection

`CheckArchitecture` SHALL enforce `uncovered_package` and `overlapping_component` rules for `jvm`, `ts`, `python`, and `rust` repositories according to `fitness.orphan_mode` (`error`, `warning`, or `off`, defaulting to `error`).

#### Scenario: Uncovered package in non-Go repository reported according to orphan_mode
- GIVEN a `ts` repository with a source directory `src/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs with default `orphan_mode` (`error`)
- THEN `C3Status` is `failed` and `Violations` contains an `uncovered_package` entry for `src/orphan`
- WHEN `CheckArchitecture` runs with `fitness.orphan_mode: warning`
- THEN `C3Status` is `passed` and `Warnings` contains an `uncovered_package` entry for `src/orphan`

#### Scenario: Overlapping C3 components in non-Go repository are detected
- GIVEN a `python` repository where directory `app/shared` matches two C3 components in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs with default `orphan_mode`
- THEN `C3Status` is `failed`
- AND `Violations` contains an `overlapping_component` entry for `app/shared`

### Requirement: Multi-language file line budget and non-code stack fallback

`CheckArchitecture` SHALL count lines of non-test source files for `jvm`, `ts`, `python`, and `rust` repositories against `fitness.max_file_lines` (default `1200`), emitting `file_line_budget` warnings without failing `C3Status`, and SHALL continue to return `c3_status: skipped_non_go` for non-code stacks (`infra`, `docs`).

#### Scenario: Oversized non-Go source file emits file_line_budget warning
- GIVEN a `ts` or `jvm` repository with a source file exceeding `fitness.max_file_lines` and no C3 import violations
- WHEN `CheckArchitecture` runs on the repository
- THEN `Legibility.OversizedFiles` includes that file with its line count
- AND `Warnings` contains a `file_line_budget` warning referencing the file path
- AND `C3Status` is `passed`

#### Scenario: Non-code stacks remain skipped_non_go
- GIVEN a repository with `stack: docs` or `stack: infra` in `openspec/architecture.yaml`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `skipped_non_go`
