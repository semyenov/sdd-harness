# Tasks: fix-ctxclient-base-branch-and-daemon-log

## Phase 1: Base Branch Resolution in ctxclient

- [x] **1.1 Route finish preflight and archive lineage checks through ResolveBaseBranch**
  - Update `preflightFinishMergeTarget` and `wasArchivedInCurrentWorktreeOrBranch` in `internal/ctxclient/agent_finish_paths.go` to resolve the base branch via `ResolveBaseBranch` instead of hardcoding `main`/`master`.
- [x] **1.2 Route review diff report and brief/wave base detection through ResolveBaseBranch**
  - Update `resolveReviewBaseRef` in `internal/ctxclient/diff_report.go` (matching `CleanReviewDiff`) and `detectBaseBranch` plus the linked-worktree base check in `internal/ctxclient/brief.go`.

## Phase 2: Daemon Single-Writer Logger

- [x] **2.1 Eliminate daemon.log double-write and unrotated FD leak**
  - Update `newDaemonLogger()` in `cmd/ctx/daemon_cmd.go` (via `newDaemonLoggerFor`) to compare `stdout` and `ctxpaths.DaemonLogPath()` with `os.SameFile` and write exclusively to `lumberjack.Logger` when they target the same file.

## Phase 3: SSE Reliability, Parallel BuildBrief Hub Calls, and Inline TUI Fixes

- [x] **3.1 Harden SSE header timeout and non-200 error body draining**
  - Update `internal/ctxclient/sse.go` to clone `*http.Transport` with a `15s` default `ResponseHeaderTimeout` (`SSEOptions.ResponseHeaderTimeout`), reuse the SSE client per `StreamEvents` call, and read+drain capped error bodies on non-200 responses.
- [x] **3.2 Parallelize post-health Hub HTTP queries in BuildBriefWithOptions**
  - Update `internal/ctxclient/brief.go` to run `ListProposals`, `/api/v1/inbox?scope=mine`, and `/api/v1/leases?active_only=true` concurrently via `sync.WaitGroup` with isolated local variables and `1500ms` per-call timeouts (coordinate synchronizing `lastQuery` in `cmd/ctx/agent_lease_test.go` if needed for `-race`).
- [x] **3.3 Avoid TUI snapshot starvation and reset workDir after worktree cleanup**
  - Update `internal/tui/inlinehelper/commands.go` (`loadSnapshotCmd` timeout budget, parallel `ListProposals`/`ListSpecs`, and synchronous `m.workDir` reset when deleted) and `internal/tui/inlinehelper/modes.go` (`refresh: true` when `res.CleanedUp == true`).

## Phase 4: Tests and Verification

- [x] **4.1 Add hermetic unit tests for all 11 OpenSpec scenarios**
  - Extend `internal/ctxclient/base_branch_test.go` and add targeted test files for SSE/parallel brief, daemon logger, and inline TUI snapshot/cleanup reset.
- [x] **4.2 Run full verification suite**
  - Run `go test -race ./internal/ctxclient/... ./cmd/ctx/... ./internal/tui/inlinehelper/...`, `make check`, and `ctx agent arch check --dir .`.
