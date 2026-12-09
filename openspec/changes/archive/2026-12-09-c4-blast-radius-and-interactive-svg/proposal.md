# Proposal: c4-blast-radius-and-interactive-svg

## Why

Teams operating across multiple repositories need immediate visibility into C2 contract impact during review checkpoints, automatic detection of contract drift when specs change during sync, and interactive navigation across C1/C2/C3 diagrams in `/architecture`.

## What Changes

- Add C2 Blast Radius analysis to CHECKPOINT 1/2 document generation (`internal/ctxclient/checkpoint.go`) by checking `openspec/architecture.yaml` exposed contracts against `/api/v1/architecture/graph` consumers and rendering a `## Blast Radius (C2)` section when consumers are affected.
- Add automatic `CONTRACT DRIFT` detection after Git source sync (`internal/jobs/sync_worker.go`), updating dependency drift status in the store and emitting deduplicated `contract_drift_detected` events.
- Enhance `/architecture` interactive SVG diagrams (`internal/api/architecture_svg.go`, `internal/api/architecture_page.go`, `internal/api/templates/architecture.html`) with clickable exposed contract badges (`/s/{slug}`), clickable C2 container nodes (`#c3-components`) with tooltips, `#c3-components` anchor section, and `tg-svg-edge-drift` / `DRIFT` markers on drifted edges while preserving strict CSP.

## Boundaries & Constraints

- **Always:** Preserve existing invariants, strict CSP (no inline `style` or scripts), deterministic verification checks, and graceful fallback when CTX Hub is unreachable.
- **Ask First:** Any public API schema change or database migration requires explicit human confirmation.
- **Never:** Bypass SDD phase gates, leak secrets, emit duplicate drift events on repeated syncs, or violate C3 architecture import rules.

## Non-Goals

- Changes to database schema, `internal/store/*`, `internal/openspec/*`, `styles.css`, or client-side JavaScript frameworks.
