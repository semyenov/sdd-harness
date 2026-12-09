# Capability: c4-blast-radius-and-interactive-svg

## ADDED Requirements

### Requirement: C2 Blast Radius in Checkpoint Documents
The system SHALL inspect local `openspec/architecture.yaml` during checkpoint document generation (`BuildCheckpointDocument` / `PublishCheckpoint`) to determine whether the active change or its delta specs touch any exposed contract in `exposes` or `containers[].exposes`, query `/api/v1/architecture/graph` when CTX Hub is reachable, and include a `## Blast Radius (C2)` section listing dependent consumer repositories, their `pinned_sha256`, and a `CONTRACT DRIFT` warning.

#### Scenario: Checkpoint includes C2 Blast Radius for exposed contract change
- **GIVEN** a worktree with `openspec/architecture.yaml` exposing contract `action-pages` and an active change modifying `specs/action-pages/spec.md`
- **AND** CTX Hub `/api/v1/architecture/graph` reports a `depends_on` consumer repository pinned to a contract SHA-256
- **WHEN** `BuildCheckpointDocument` or `PublishCheckpoint` builds the checkpoint document
- **THEN** `body_markdown` includes a `## Blast Radius (C2)` section listing the consumer repository, its `pinned_sha256`, and a `CONTRACT DRIFT` warning

#### Scenario: Checkpoint falls back gracefully when Hub is unavailable
- **GIVEN** a worktree with `openspec/architecture.yaml` exposing contract `action-pages` and an active change touching it
- **AND** CTX Hub `/api/v1/architecture/graph` is unreachable or returns an error
- **WHEN** `BuildCheckpointDocument` builds the checkpoint document
- **THEN** checkpoint generation succeeds without error

### Requirement: Automatic CONTRACT DRIFT Detection on Source Sync
The system SHALL verify exposed contract spec SHA-256 hashes against `pinned_sha256` in `repo_dependencies` after Git source synchronization, mark mismatched dependencies as drifted, and publish a deduplicated `contract_drift_detected` event so `/api/v1/architecture/graph` and `/architecture` reflect drift automatically.

#### Scenario: Sync marks CONTRACT DRIFT and emits deduplicated event
- **GIVEN** a provider repository with a synced contract spec and a consumer repository dependency pinned to an older SHA-256
- **WHEN** Git source synchronization runs in `RunSourceSyncByName`
- **THEN** the consumer dependency is marked `drifted=true`
- **AND** a `contract_drift_detected` event is appended to the event stream
- **AND** running synchronization again without further changes does not emit a duplicate `contract_drift_detected` event

### Requirement: Interactive SVG Navigation and Drift Highlighting on Architecture Page
The system SHALL render clickable SVG links for exposed contract badges (`/s/{slug}`), clickable C2 container nodes (`#c3-components`) with tooltips, an `id="c3-components"` anchor in `/architecture`, and `tg-svg-edge-drift` class with `DRIFT` label on drifted edges while preserving strict CSP without inline `style` attributes.

#### Scenario: Architecture page renders clickable C2 nodes, contract links, and drift markers under strict CSP
- **GIVEN** registered repositories with C1/C2/C3 architecture metadata and a drifted contract dependency
- **WHEN** an authenticated user requests `/architecture` (C1/C2 and landscape views)
- **THEN** C1/C2 SVG renders clickable `<a href="/s/...">` links for exposed contracts and `<a href="#c3-components">` links with `<title>` tooltips for C2 containers
- **AND** the HTML contains `id="c3-components"` and no inline `style="` attributes under strict `Content-Security-Policy`
- **AND** landscape SVG marks drifted edges with `tg-svg-edge-drift`, `DRIFT` label, and clickable `<a href="/s/...">` link
