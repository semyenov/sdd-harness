# Design: c4-blast-radius-and-interactive-svg

## Architecture

This change connects three layers of the C4 architecture workflow without altering persistence schemas or introducing client-side JS:

1. **Checkpoint Blast Radius (C2):**
   - `CheckpointBuildOptions` accepts an optional `Client *Client` (automatically populated by `PublishCheckpoint`).
   - `BuildCheckpointDocument` loads `openspec/architecture.yaml` via `openspec.LoadArchitecture(absDir)` if present, collects exposed contract slugs from `exposes` and `containers[].exposes`, and matches them against the change slug and capability directory names in `openspec/changes/<change>/specs/<cap>/spec.md`.
   - When at least one exposed contract is touched and a Hub client is available, it fetches `GET /api/v1/architecture/graph` with a bounded timeout (graceful fallback on error), finds all `depends_on` edges targeting the provider repository and touched contract slugs, and renders a deterministic `## Blast Radius (C2)` section in `body_markdown` listing each consumer, `pinned_sha256`, and `CONTRACT DRIFT` warning.

2. **Automatic CONTRACT DRIFT on Sync:**
   - After `gitsource.Sync` completes in `RunSourceSyncByName` (`internal/jobs/sync_worker.go`), `DetectContractDrift(ctx, repo)` scans registered repositories and their `ListRepoDependents`.
   - For each `(provider_repo_id, contract_slug)`, it resolves the current spec SHA-256 (`CurrentSHA256`, falling back to `ApprovedSHA256`) via `GetSpecByRepoSlug` (with fallback to `GetSpecBySlug`), captures prior drift state, and invokes `MarkContractDrift`.
   - For dependencies transitioning from non-drifted to drifted (`!wasDrifted && dep.Drifted`), it appends a `contract_drift_detected` event via `AppendEvent` with structured metadata, avoiding duplicate events on repeated syncs.

3. **Interactive SVG & C3 Anchor in `/architecture`:**
   - `renderC2SVG` wraps each C2 container body in `<a href="#c3-components" class="tg-svg-link">` with a descriptive `<title>` tooltip, while keeping sibling exposed contract pills wrapped in `<a href="/s/{escaped_slug}" class="tg-svg-link">` with `<title>`.
   - `renderLandscapeSVG` marks drifted edges with class `tg-svg-edge is-drift tg-svg-edge-drift`, `DRIFT` label, and clickable `<a href="/s/{escaped_slug}">` link.
   - `architecture_page.go` and `templates/architecture.html` expose C3 component summaries and ensure a unique `id="c3-components"` anchor is rendered whenever C3 components exist, with zero inline `style` attributes.

## Code Map

- `internal/ctxclient/checkpoint.go` -- C2 Blast Radius detection and `## Blast Radius (C2)` Markdown section generation.
- `internal/jobs/sync_worker.go` -- `DetectContractDrift` invoked after Git sync to mark drifted dependencies and emit deduplicated `contract_drift_detected` events.
- `internal/api/architecture_svg.go` -- Clickable C2 container nodes (`#c3-components`), clickable contract pills (`/s/{slug}`), tooltips, and `tg-svg-edge-drift` / `DRIFT` markers.
- `internal/api/architecture_page.go` -- Populate C3 component list data for the `#c3-components` anchor section.
- `internal/api/templates/architecture.html` -- Render `id="c3-components"` anchor without inline styles.
- `internal/ctxclient/c4_blast_radius_test.go` -- Automated tests for C2 Blast Radius in checkpoints and Hub fallback.
- `internal/jobs/c4_drift_test.go` -- Automated tests for automatic `CONTRACT DRIFT` detection and event deduplication.
- `internal/api/c4_interactive_svg_test.go` -- Automated tests for interactive SVG links, C3 anchor, drift classes, XSS escaping, and CSP compliance.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/ctxclient/... ./internal/jobs/... ./internal/api/...`
- `ctx agent arch check --dir <worktree>`
- `ctx agent spec validate --dir <worktree> --change c4-blast-radius-and-interactive-svg`
