---
wave: 2
owned_paths:
  - internal/ctxclient/agent_finish_paths.go
  - internal/ctxclient/diff_report.go
  - internal/ctxclient/brief.go
  - internal/ctxclient/base_branch_test.go
  - internal/ctxclient/sse.go
  - cmd/ctx/daemon_cmd.go
  - internal/tui/inlinehelper/commands.go
  - internal/tui/inlinehelper/modes.go
---
# Proposal: fix-ctxclient-base-branch-and-daemon-log

## Why

Production usage across brownfield repositories and long-running workstations exposed three reliability and latency defects in `ctxclient`, `ctx daemon`, and the inline TUI:

1. Hardcoded `main`/`master` branch checks remain in `preflightFinishMergeTarget`, `wasArchivedInCurrentWorktreeOrBranch`, `resolveReviewBaseRef`, and `detectBaseBranch` / `brief.go`, causing `ctx agent finish --merge`, `ctx agent diff`, `ctx agent checkpoint create --stage review`, `ctx brief`, and `ctx wave status` to fail or fall back to `"HEAD"` on `develop` or custom `openspec/config.yaml` `base_branch` repositories.
2. `newDaemonLogger()` in `cmd/ctx/daemon_cmd.go` unconditionally wraps `os.Stdout` and `lumberjack.Logger` in `io.MultiWriter(os.Stdout, rotator)`. When `os.Stdout` is already redirected to `~/.ctx/daemon.log` (by LaunchAgent, `ctx doctor --fix`, `ctx hook`, or `ctx chat`), every JSON log line is written twice and `os.Stdout` holds an unrotated file descriptor after lumberjack rotates `daemon.log`.
3. `Client.StreamEvents` has `Timeout: 0` with no `ResponseHeaderTimeout` and does not drain capped non-200 bodies; `BuildBriefWithOptions` runs its three post-health Hub queries sequentially (up to `4.5s` worst case) which also starves the inline TUI's `3s` snapshot timeout; and the inline TUI leaves `m.workDir` pointing at a deleted worktree after `FinishChange` succeeds with `res.CleanedUp == true`.

## What Changes

- **Brownfield base-branch resolution (`brownfield-base-branch-and-ctxignore`)**: Route `preflightFinishMergeTarget`, `wasArchivedInCurrentWorktreeOrBranch`, `resolveReviewBaseRef`, `detectBaseBranch`, and linked-worktree touched-file base checks through `ResolveBaseBranch`.
- **Single-writer daemon logging (`daemon-self-heal-and-doctor-fix`)**: In `cmd/ctx/daemon_cmd.go`, detect via `os.SameFile` when `os.Stdout` already targets `ctxpaths.DaemonLogPath()` and write `slog` exclusively to `lumberjack.Logger`.
- **SSE reliability and parallel `BuildBrief` Hub calls (`ctx-cli-and-home`)**: Add a `15s` default `ResponseHeaderTimeout` on a cloned transport and capped non-200 response body draining/reporting in `internal/ctxclient/sse.go`; parallelize the three post-health Hub queries (`ListProposals`, `/api/v1/inbox`, `/api/v1/leases`) in `internal/ctxclient/brief.go` via `sync.WaitGroup`.
- **Inline TUI snapshot budget and post-cleanup `workDir` reset (`inline-tui-polish`)**: Increase the `loadSnapshotCmd` timeout budget and parallelize its Hub review fetches in `internal/tui/inlinehelper/commands.go`; trigger post-cleanup refresh in `internal/tui/inlinehelper/modes.go` and synchronously reset `m.workDir` to the surviving main repository root in `loadSnapshotCmd` when the active worktree was deleted.

## Boundaries & Constraints

- **Always:**
  - Keep all changes within pure Go (`go 1.26+`), native `git` via `os/exec`, and existing project dependencies.
  - Keep all tests hermetic (`t.TempDir()`, `CTX_HOME`, `HOME`) and data-race-free under `go test -race ./...`.
  - Preserve full backward compatibility for existing `main`/`master` repositories, `BuildBrief` / `BuildBriefWithOptions` contracts, and foreground/Docker daemon stdout logging.
- **Ask First:**
  - Any modification to files outside `owned_paths` (note: `cmd/ctx/agent_lease_test.go:89` has an unsynchronized `lastQuery` variable in its mock HTTP handler that needs synchronization once `BuildBrief` parallelizes Hub calls).
  - Any HTTP API contract change on `ctx-serve` (none is needed here).
- **Never:**
  - Mutate `http.DefaultTransport` or caller-owned `*http.Transport` instances in place.
  - Mutate `inlinehelper.Model.workDir` from a background `tea.Cmd` goroutine.
  - Bypass SDD phase gates or log raw tokens, credentials, or PII.

## Non-Goals

- Changing `ctx-serve` REST/SSE endpoints, PostgreSQL schema, or OpenViking governance rules.
- Refactoring `internal/tui/inlinehelper/helper.go` or `update.go` outside the declared `owned_paths`.
- Changing `ResolveBaseBranch` priority order already specified in `openspec/specs/brownfield-base-branch-and-ctxignore/spec.md`.
