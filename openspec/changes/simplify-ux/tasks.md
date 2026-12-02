# Tasks: Rebuild the Operator TUI

- [x] Build the new Bubble Tea application and task workspace behind
  `tui.Run`. Cover startup, empty and offline states, focus, mouse, compact
  layout, and back navigation. Verify with `go test ./internal/tui ./cmd/ctx`.
- [x] Connect managed task discovery and creation, worktree switching, local
  OpenSpec and Git, lifecycle transitions, and verification. Cover delayed
  results, the analytics-to-code workflow, and confirmation targets. Verify
  with `go test ./internal/tui ./internal/ctxclient ./internal/openspec`.
- [x] Build embedded chat and the explicit external agent action. Cover
  drafts, isolation, resume, cancellation during startup and streaming, and
  state refresh. Verify with `go test -race ./internal/tui ./internal/ctxclient`.
- [x] Build palette destinations for Team and System. Cover role enforcement,
  exact-hash confirmation, conflict and secret-scan feedback, SSE replay, and
  offline behavior. Verify with `go test -race ./internal/tui`.
- [x] Validate the change with
  `go run ./cmd/ctx spec validate --change simplify-ux`. Smoke test startup,
  command search, back navigation, and quitting offline at 120x30, 80x24,
  and 60x18.
- [ ] Run the unfiltered `go test -race ./...` before archive. The suite passes
  in this environment with nine listener-dependent tests excluded. The
  unfiltered run requires permission to bind a local TCP port.
