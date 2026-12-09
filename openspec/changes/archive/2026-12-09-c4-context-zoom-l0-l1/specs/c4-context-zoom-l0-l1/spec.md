# Capability: c4-context-zoom-l0-l1

## ADDED Requirements

### Requirement: Pure C4 L0 and L1 Renderers
The system SHALL provide pure, deterministic functions in `internal/openspec` to render a compact C4 L0 summary (C1 context and C2 container list) and a C4 L1 overview (C2 contracts and C3 component import boundaries) from an `ArchitectureManifest`.

#### Scenario: Render C4 L0 summary with C1 context and C2 containers
- **GIVEN** a valid `ArchitectureManifest` with C1 system, external actors, external systems, and C2 containers with exposed contracts
- **WHEN** `RenderC4L0Summary` is called
- **THEN** it returns a compact deterministic string containing the system name, stack, external actors/systems, and sorted C2 containers with their exposed contracts

#### Scenario: Render C4 L1 overview with C2 contracts and C3 boundaries deterministically
- **GIVEN** two equivalent `ArchitectureManifest` values with differently ordered containers, exposes, dependencies, and C3 components
- **WHEN** `RenderC4L1Overview` is called on each manifest
- **THEN** both calls return identical strings containing C2 `exposes`/`depends_on` contracts and C3 components with `packages`, `allowed_imports`, and `stdlib_only`

### Requirement: C4 L0 Summary in Brief
The system SHALL embed the C4 L0 architecture summary into `ctxclient.BuildBrief` when `openspec/architecture.yaml` exists in the worktree and skip cleanly when it is absent.

#### Scenario: BuildBrief includes C4 L0 summary when architecture manifest exists
- **GIVEN** a git worktree containing a valid `openspec/architecture.yaml`
- **WHEN** `ctxclient.BuildBrief` is executed for that worktree
- **THEN** `BriefSummary.ArchL0Summary` is populated with the C4 L0 summary and included in both JSON serialization and text formatting

#### Scenario: BuildBrief succeeds without architecture manifest
- **GIVEN** a git worktree without `openspec/architecture.yaml`
- **WHEN** `ctxclient.BuildBrief` is executed for that worktree
- **THEN** `BuildBrief` succeeds without error and `BriefSummary.ArchL0Summary` is empty

### Requirement: C4 L1 Architecture Overview in ContextPack
The system SHALL embed a C4 L1 architecture overview in `contextpack.Assemble` from registered repositories and dependencies in `store`, respecting `MaxBytes` and preserving C3 import boundaries without importing `internal/openspec`.

#### Scenario: Assemble includes C4 L1 overview with drift and C3 boundaries from store
- **GIVEN** a `store.Repository` containing a registered repository with `ArchitectureJSON` (C2 containers and C3 components) and a drifted `RepoDependency`
- **WHEN** `contextpack.Assemble` is called
- **THEN** `Response.ArchitectureOverview` contains the C2 containers, `exposes`, `depends_on` with a `DRIFT` marker, and C3 component `allowed_imports`, and `TotalBytes` accounts for its size

#### Scenario: Assemble respects MaxBytes budget for C4 L1 overview
- **GIVEN** a `store.Repository` with registered repositories whose C4 L1 overview exceeds the requested `MaxBytes`
- **WHEN** `contextpack.Assemble` is called with a small `MaxBytes` limit
- **THEN** `Response.TotalBytes` does not exceed `MaxBytes` and `Response.ArchitectureOverview` is truncated or omitted to fit within the budget
