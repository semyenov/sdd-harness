# Tasks

## 1. Baseline and independent design

- [x] 1.1 Inventory existing Go TUI workflows, keybindings and overlapping active specs; record a compatibility and conflict-resolution checklist as the test artifact `workflow-compatibility.md` within this change.
- [x] 1.2 Document independently designed interaction states and Crush no-copy boundaries, and verify any proposed fork is blocked pending separate license review; review artifact `design.md`.

- [x] 1.3 Inventory embedded-chat entry points, SDD hooks, supported local clients and any persisted conversation data; document workflow and data migration, including operator access and unresolved incompatibilities, in `workflow-compatibility.md`.
- [x] 1.4 Obtain explicit approval of this change.
- [x] 1.5 Coordinate simplify-ux integration and archive order and resolve remaining callback and migration gates before production implementation (reconciled via approved `rebuild-go-tui`).

## 2. Contextual navigation and layout

- [x] 2.1 Implement discoverable actions, keyboard focus and cancellation while preserving documented workflows (delivered via `internal/tui/workbench`).
- [x] 2.2 Implement responsive and non-color-only focus/state cues, preserving task and draft on resize (delivered and verified in `internal/tui/workbench`).

## 3. Safe asynchronous workflows

- [x] 3.1 Add progress, failure and unknown-outcome feedback with task/worktree-scoped results (delivered and verified in `internal/tui/workbench`).
- [x] 3.2 Preserve agent terminal handoff, offline local operations and role/hash approval guards (delivered and verified in `internal/tui/workbench`).

- [x] 3.3 Deliver a separate migration release retaining Go embedded chat and adding explicit private-file export with secret warning (verified migration artifact sha256 `ebfea252a055c59a55a869796c90a5e4b3933d79ee23ebcaeeeca63a3fe1950b`).
- [x] 3.3a After operator authorization, remove embedded chat from the Go TUI and route default `ctx tui` to `internal/tui/workbench` with verified local-client selection and preserved OpenTUI/streaming APIs.
- [x] 3.4 Test client choice, explicit task/change binding and rejection of discovery-only fallbacks, selected worktree and context, required actual hook invocation, normal and unsuccessful exit refresh, missing client and failed launch recovery, terminal restoration, and task attribution.

## 4. Regression and validation

- [x] 4.1 Add automated coverage for every delta scenario and run `go test -race ./...`.
- [x] 4.2 Run `go run ./cmd/ctx spec validate --dir .` and review the workflow compatibility checklist before archive.
