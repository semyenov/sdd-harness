# c4-export-and-drift-gate Specification

## Purpose

Define deterministic export of `openspec/architecture.yaml` into Structurizr DSL and Mermaid C4 diagrams (`ctx arch export`), and automated C1/C2 drift detection (`CheckC4Drift`) enforced during `arch check` and CHECKPOINT 2.

## ADDED Requirements

### Requirement: Deterministic Structurizr DSL Export
The system SHALL export a valid `ArchitectureManifest` into a deterministic Structurizr DSL workspace string covering C1 external actors and external systems, C2 containers, C3 components, `allowed_imports` and `depends_on` relationships, and `systemContext`/`container`/`component` views.

#### Scenario: Export manifest to Structurizr DSL
- **WHEN** `ExportArchitectureStructurizr` is called with a valid `ArchitectureManifest` containing C1 actors/systems, C2 containers, and C3 components
- **THEN** it returns a valid Structurizr DSL workspace containing `workspace`, `model`, `person`, `softwareSystem`, `container`, `component`, relationship arrows (`->`), and `views` blocks

#### Scenario: Structurizr DSL export is deterministic regardless of input ordering
- **WHEN** `ExportArchitectureStructurizr` is called twice on equivalent manifests whose `external_actors`, `external_systems`, `containers`, `components`, and `allowed_imports` slices are in different orders
- **THEN** both calls produce byte-for-byte identical output

#### Scenario: Nil manifest returns an error
- **WHEN** `ExportArchitectureStructurizr` is called with a `nil` manifest
- **THEN** it returns a non-nil error

### Requirement: Deterministic Mermaid C4 Export
The system SHALL export a valid `ArchitectureManifest` into a deterministic Mermaid `C4Container` diagram string covering C1 external actors, C1 external systems, C2 containers inside a `System_Boundary`, and `Rel` edges.

#### Scenario: Export manifest to Mermaid C4
- **WHEN** `ExportArchitectureMermaid` is called with a valid `ArchitectureManifest`
- **THEN** it returns a Mermaid `C4Container` diagram containing `Person`, `System_Ext`, `System_Boundary`, `Container`, and `Rel` directives with properly escaped labels

#### Scenario: Mermaid C4 export is deterministic regardless of input ordering
- **WHEN** `ExportArchitectureMermaid` is called twice on equivalent manifests with reordered slices
- **THEN** both calls produce byte-for-byte identical output

#### Scenario: Unsupported export format is rejected
- **WHEN** `ExportArchitecture` is called with an unsupported format such as `graphviz`
- **THEN** it returns a non-nil error naming the unsupported format

### Requirement: C1/C2 Architecture Drift Detection
The system SHALL detect C1/C2 drift between the repository filesystem and `openspec/architecture.yaml` by verifying actual `cmd/*` `package main` entrypoints and declared `exposes` contract slugs.

#### Scenario: Clean repository passes C1/C2 drift check
- **WHEN** every `cmd/<name>` directory containing `package main` is covered by a C2 container or C3 component package in `openspec/architecture.yaml` and every exposed `slug` has an existing `openspec/specs/<slug>/spec.md`
- **THEN** `CheckC4Drift` returns `status: "passed"` with zero error findings

#### Scenario: Undeclared cmd entrypoint triggers drift error
- **WHEN** the repository contains a `cmd/new-tool/main.go` with `package main` that is not mapped to any C2 container or C3 component in `openspec/architecture.yaml`
- **THEN** `CheckC4Drift` returns `status: "drift_detected"` with a finding having `rule: "undeclared_entrypoint"`, `severity: "error"`, and `subject: "cmd/new-tool"`

#### Scenario: Missing exposed contract spec triggers drift error
- **WHEN** `openspec/architecture.yaml` declares an exposed contract `slug: "billing-api"` (at repo or container level) and `openspec/specs/billing-api/spec.md` does not exist
- **THEN** `CheckC4Drift` returns `status: "drift_detected"` with a finding having `rule: "missing_exposed_spec"`, `severity: "error"`, and `subject: "billing-api"`

#### Scenario: Missing C1 system name emits warning without blocking
- **WHEN** `openspec/architecture.yaml` declares containers but leaves `c1.system` empty, and all entrypoints and exposed specs are valid
- **THEN** `CheckC4Drift` returns `status: "warning"` with a finding having `rule: "missing_c1_system"` and `severity: "warning"`

### Requirement: CLI Export Command and CHECKPOINT 2 Drift Reporting
The `ctx` CLI SHALL provide `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]` and SHALL surface C1/C2 drift findings in `arch check` so CHECKPOINT 2 blocks unaddressed C1/C2 drift.

#### Scenario: Export to stdout via CLI
- **WHEN** a user runs `ctx arch export --format mermaid --dir <repo>`
- **THEN** the command writes the deterministic Mermaid C4 diagram to stdout and exits with code 0

#### Scenario: Export to file via --out flag
- **WHEN** a user runs `ctx arch export --format structurizr --dir <repo> --out <path>/arch.dsl`
- **THEN** the command creates parent directories if needed, writes the Structurizr DSL to `<path>/arch.dsl`, and exits with code 0

#### Scenario: Drift check fails on error-severity C1/C2 drift
- **WHEN** `arch check` runs on a repository with an `undeclared_entrypoint` or `missing_exposed_spec` finding
- **THEN** the output reports the C1/C2 drift findings and exits with a non-zero status code
