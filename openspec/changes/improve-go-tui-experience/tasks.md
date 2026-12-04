# Tasks

## 1. Baseline and independent design

- [x] 1.1 Inventory existing Go TUI workflows, keybindings and overlapping active specs; record a compatibility and conflict-resolution checklist as the test artifact `workflow-compatibility.md` within this change.
- [x] 1.2 Document independently designed interaction states and Crush no-copy boundaries, and verify any proposed fork is blocked pending separate license review; review artifact `design.md`.

- [x] 1.3 Inventory embedded-chat entry points, SDD hooks, supported local clients and any persisted conversation data; document workflow and data migration, including operator access and unresolved incompatibilities, in `workflow-compatibility.md`.
- [x] 1.4 Obtain explicit approval of this change.
- [ ] 1.5 Coordinate simplify-ux integration and archive order and resolve remaining callback and migration gates before production implementation; approval alone does not resolve them.

## 2. Contextual navigation and layout

- [ ] 2.1 Implement discoverable actions, keyboard focus and cancellation while preserving documented workflows; verify with `go test ./internal/tui/...`.
- [ ] 2.2 Implement responsive and non-color-only focus/state cues, preserving task and draft on resize; verify with `go test ./internal/tui/...` and a documented narrow/wide and light/dark terminal smoke checklist.

## 3. Safe asynchronous workflows

- [ ] 3.1 Add progress, failure and unknown-outcome feedback with task/worktree-scoped results; verify with `go test ./internal/tui/...` using delayed and failed operations.
- [ ] 3.2 Preserve agent terminal handoff, offline local operations and role/hash approval guards; verify with `go test ./internal/tui/... ./internal/ctxclient/...` and the agent suspend/resume smoke checklist.

- [ ] 3.3 Deliver a separate migration release retaining Go embedded chat and adding explicit private-file export with secret warning; test it, document and communicate availability, and give operators an opportunity to export while their session is running.
- [ ] 3.3a Only after the migration release and communication/opportunity gate, remove embedded chat from the Go TUI and migrate entry points to supported local-client selection with explicit task/change session bindings and verified SDD hooks; leave OpenTUI and shared streaming APIs unchanged.
- [ ] 3.4 Test client choice, explicit task/change binding and rejection of discovery-only fallbacks, selected worktree and context, required actual hook invocation, normal and unsuccessful exit refresh, missing client and failed launch recovery, terminal restoration, and task attribution; add manual handoff smoke coverage.

## 4. Regression and validation

- [ ] 4.1 Add automated coverage for every delta scenario and run `go test ./...`.
- [x] 4.2 Run `go run ./cmd/ctx spec validate --dir .` and review the workflow compatibility checklist before archive.
