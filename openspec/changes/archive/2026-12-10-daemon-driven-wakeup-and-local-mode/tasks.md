# Tasks: Daemon-Driven Wakeup and Local Mode

- [x] Create OpenSpec change artifacts (`proposal.md`, `design.md`, `tasks.md`, `specs/harness-daemon-and-hooks/spec.md`)
- [x] Implement `PageDecision`, `SessionBinding.PendingPageDecisions`, `RecordPageDecision`, and single-delivery injection in `Engine.Handle`
- [x] Wire `EventActionPageResponded` in `ApplyEventEffectsDurably` to record `PageDecision`
- [x] Implement `LocalMode` / `Mode == "local"` in `DaemonConfig` and `Daemon` (skip SSE, lease, remote audit flush, and Hub HTTP calls without warnings)
- [x] Add hermetic unit tests (`t.TempDir()`, no host `~/.ctx`) covering both Daemon-Driven Wakeup and LocalMode
- [x] Run `go vet ./internal/harness/...` and `go test -race ./internal/harness/...`
