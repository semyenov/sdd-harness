# Tasks: c4-blast-radius-and-interactive-svg

## Phase 1: Implementation

- [x] **1.1 Add C2 Blast Radius analysis to checkpoint builder**
  - Detect touched exposed contracts from `openspec/architecture.yaml` and change delta specs in `internal/ctxclient/checkpoint.go`.
  - Query `/api/v1/architecture/graph` with graceful fallback and insert `## Blast Radius (C2)` into checkpoint `body_markdown`.
- [x] **1.2 Add automatic CONTRACT DRIFT detection to sync worker**
  - Implement `DetectContractDrift` in `internal/jobs/sync_worker.go` and invoke it after Git source sync.
  - Mark drifted `repo_dependencies` and emit deduplicated `contract_drift_detected` events.
- [x] **1.3 Enhance interactive SVG and C3 anchor on `/architecture`**
  - Add clickable C2 container nodes (`#c3-components`) with `<title>` tooltips, clickable contract badges (`/s/{slug}`), and `tg-svg-edge-drift` / `DRIFT` markers in `internal/api/architecture_svg.go`.
  - Add `id="c3-components"` anchor and C3 component summary section in `internal/api/architecture_page.go` and `internal/api/templates/architecture.html` without inline styles.

## Phase 2: Automated Tests & Verification

- [x] **2.1 Add hermetic tests for all OpenSpec scenarios**
  - Add `internal/ctxclient/c4_blast_radius_test.go`.
  - Add `internal/jobs/c4_drift_test.go`.
  - Add `internal/api/c4_interactive_svg_test.go`.
- [x] **2.2 Run full verification suite**
  - Run `gofmt -s -w`, `go vet ./...`, `go test -race -count=1 ./internal/ctxclient/... ./internal/jobs/... ./internal/api/...`, `ctx agent arch check`, and `ctx agent spec validate`.
