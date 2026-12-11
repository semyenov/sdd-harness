# Design: fix-ctxclient-base-branch-and-daemon-log

## Architecture

### 1. Unified `ResolveBaseBranch` usage in `internal/ctxclient`
- **`preflightFinishMergeTarget` (`internal/ctxclient/agent_finish_paths.go`)**:
  - Under `AcquireRepoMergeLock(ctx, mainRoot, branch, DefaultMergeLockTimeout)`, call `resolvedBase, baseErr := ResolveBaseBranch(ctx, mainRoot, "")` and normalize `resolvedBase = strings.TrimPrefix(strings.TrimSpace(resolvedBase), "origin/")`.
  - Allow `mainBranch` when `bErr == nil` and `mainBranch` is neither empty nor `HEAD`/`DETACHED`, and either `(baseErr == nil && resolvedBase != "" && mainBranch == resolvedBase)` or `mainBranch == "main" || mainBranch == "master"`.
  - Reject any non-base branch (e.g., `feat/other`) with an explicit error stating the expected base branch (`resolvedBase` when resolved, otherwise `main` or `master`, including `baseErr` if `ResolveBaseBranch` failed).
- **`wasArchivedInCurrentWorktreeOrBranch` (`internal/ctxclient/agent_finish_paths.go`)**:
  - Build the candidate base-ref order starting with `ResolveBaseBranch(ctx, absDir, "")` (when non-empty and error-free), followed by deduplicated `"main"` and `"master"` fallbacks.
  - Use the first candidate returning a non-empty `git merge-base HEAD <ref>` as `baseRef`/`baseSHA` for `baseSHA..HEAD` archive diff, `isGitAncestor`, and post-merge `--ancestry-path` checks.
- **`resolveReviewBaseRef` (`internal/ctxclient/diff_report.go`)**:
  - Preserve `ValidateGitBaseRef(ctx, absDir, baseRef)` when `baseRef != ""`.
  - When `baseRef == ""`, match `CleanReviewDiff` (`agent_ops.go`): call `ResolveBaseBranch(ctx, absDir, "")` and compute `git merge-base HEAD <resolved>` (with fallback to `"main"`/`"master"` only if `ResolveBaseBranch` returns an error), falling back to `"HEAD"` only if no merge-base exists.
- **`detectBaseBranch` and linked-worktree checks (`internal/ctxclient/brief.go`)**:
  - Current `HEAD` (after commit `86035c27`) defines `BuildBriefWithOptions`, parallel linked-worktree inspection (line 355-401), touched-file base check (line 380), and `detectBaseBranch` (line 489-496).
  - Route `detectBaseBranch(ctx, dir)` through `ResolveBaseBranch(ctx, dir, "")`, returning the resolved branch on success (or falling back to `main`/`master` / `""`).
  - Update line 380 in `collectLinkedWorktreeBriefsWithOptions` so linked-worktree touched files are skipped when `wt.IsMain`, `wt.Branch == "main"`, `wt.Branch == "master"`, or `wt.Branch == strings.TrimPrefix(baseBranch, "origin/")`, while feature worktrees compute diffs against the resolved `baseBranch`.

### 2. Single-writer `daemon.log` rotation (`cmd/ctx/daemon_cmd.go`)
- Split `newDaemonLogger()` into a testable helper `newDaemonLoggerFor(stdout *os.File, logPath string) (*slog.Logger, func())` with `newDaemonLogger()` delegating to `newDaemonLoggerFor(os.Stdout, ctxpaths.DaemonLogPath())`.
- When `logPath != ""` and `os.MkdirAll(filepath.Dir(logPath), 0o700)` succeeds, instantiate the `lumberjack.Logger` (`MaxSize: 20`, `MaxBackups: 3`, `MaxAge: 14`, `Compress: true`).
- Compare `stdout.Stat()` and `os.Stat(logPath)` using `os.SameFile(stdoutInfo, logInfo)`:
  - When `stdout == nil` or `os.SameFile` is true, set `out = rotator` directly so `slog` writes exclusively through `lumberjack.Logger` (no double writes, no interleaved lines, no leaked unrotated FD).
  - Otherwise (interactive terminal, pipe, Docker container stdout, or distinct file), set `out = io.MultiWriter(stdout, rotator)`.

### 3. SSE reliability, parallel `BuildBrief` Hub calls, and inline TUI resilience
- **SSE (`internal/ctxclient/sse.go`)**:
  - Add optional `ResponseHeaderTimeout time.Duration` to `SSEOptions` (defaulting to `defaultSSEResponseHeaderTimeout = 15 * time.Second`).
  - Construct the SSE `*http.Client` (`Timeout: 0`) once per `StreamEvents` lifecycle (closing idle connections on exit via `defer sseClient.CloseIdleConnections()`), cloning `c.HTTP.Transport` when it is a `*http.Transport` or cloning `http.DefaultTransport.(*http.Transport)` when nil, and setting `ResponseHeaderTimeout` on the clone without mutating shared transports. Preserve custom non-`*http.Transport` `RoundTripper` implementations as-is.
  - Add helper `readCappedErrorBody(resp *http.Response) string` that reads up to `4096` bytes (`io.LimitReader(resp.Body, 4096)`), drains up to another `4096` bytes to `io.Discard` for HTTP/1.1 connection reuse, and returns `strings.TrimSpace(string(b))` or `resp.Status` when empty. Use it on non-200 responses in `streamOnce` and `>= 400` responses in `ListEventsOnce` (keeping `409 Conflict` epoch/boundary parsing intact).
- **Parallel `BuildBrief` Hub calls (`internal/ctxclient/brief.go`)**:
  - In `BuildBriefWithOptions` (lines 195-219 on current `HEAD`), after `client.Health` succeeds, launch the 3 independent Hub calls (`ListProposals`, `GET /api/v1/inbox?scope=mine`, `GET /api/v1/leases?active_only=true`) concurrently using `sync.WaitGroup`.
  - Each goroutine creates its own `context.WithTimeout(ctx, 1500*time.Millisecond)` (with `defer cancel()`) and writes strictly to its own local variable (`pendingProposals`, `openInboxCount`, `leases`); assign into `cpSummary` and `activeLeases` only after `hubWG.Wait()`.
  - **Known test race note (from commit `86035c27`)**: `cmd/ctx/agent_lease_test.go:85-89` writes to an unsynchronized `lastQuery` variable inside its `httptest.NewServer` handler. When `BuildBrief` issues concurrent Hub requests, `go test -race ./cmd/ctx/...` will flag that test handler unless `lastQuery` is synchronized (e.g., via `sync.Mutex` or `atomic.Value`); flag/coordinate this small test fix before implementation.
- **Inline TUI snapshot budget & post-cleanup `workDir` (`internal/tui/inlinehelper/commands.go`, `modes.go`)**:
  - In `commands.go` `loadSnapshotCmd()`:
    - Increase the snapshot context timeout from `3s` to `10s` so `BuildBrief` plus review fetches do not starve.
    - When `cl != nil && brief.ControlPlane.Reachable`, fetch `ListProposals` and `ListSpecs` concurrently with `sync.WaitGroup` and per-call bounded timeouts (`4s`), merging deterministically (proposals first, then specs) after `Wait()`.
    - Before capturing `workDir := m.workDir` (running synchronously on the Bubble Tea `Update`/`Init` goroutine), check if `m.workDir` is missing on disk (`os.Stat`). If missing, resolve the surviving main repository root synchronously via `resolveSurvivingRepoRoot(m.workDir, m.cfg.WorkDir, m.brief)` (checking existing `m.cfg.WorkDir`, nearest ancestor directory containing `.git`, and existing paths in `m.brief.LinkedWorktrees` resolved to `wt.IsMain` via `ctxclient.ListWorktrees`), assign `m.workDir = root` on the main goroutine (zero data race), and load the snapshot from the new `m.workDir`.
  - In `modes.go` `runDoneOption()`:
    - When `FinishChange` succeeds with `res.CleanedUp == true`, return `actionDoneMsg` with `refresh: true` and `goToMenu: true` (instead of `refresh: !res.CleanedUp`), so `Model.Update` immediately invokes `m.loadSnapshotCmd()`, resetting `m.workDir` to the repository root and refreshing state cleanly without touching `helper.go` or `update.go`.

## Code Map

- `internal/ctxclient/agent_finish_paths.go` -- use `ResolveBaseBranch` in `preflightFinishMergeTarget` and `wasArchivedInCurrentWorktreeOrBranch`.
- `internal/ctxclient/diff_report.go` -- route `resolveReviewBaseRef` through `ResolveBaseBranch` (matching `CleanReviewDiff`).
- `internal/ctxclient/brief.go` -- route `detectBaseBranch` and linked-worktree base check (line 380) through `ResolveBaseBranch`; parallelize post-health Hub queries (`ListProposals`, `/api/v1/inbox`, `/api/v1/leases`) via `sync.WaitGroup`.
- `internal/ctxclient/base_branch_test.go` -- add unit tests covering `preflightFinishMergeTarget`, `wasArchivedInCurrentWorktreeOrBranch`, `BuildReviewDiffReport`, `detectBaseBranch`, and `BuildBrief` on `develop` and custom `base_branch` repos.
- `internal/ctxclient/sse.go` -- clone transport with bounded `ResponseHeaderTimeout` (`15s` default, configurable via `SSEOptions.ResponseHeaderTimeout`), reuse SSE client across reconnects, and drain/report capped non-200 error bodies.
- `cmd/ctx/daemon_cmd.go` -- check `os.SameFile(stdoutInfo, logInfo)` in `newDaemonLogger()` / `newDaemonLoggerFor()` to write exclusively to `lumberjack.Logger` when stdout targets `daemon.log`.
- `internal/tui/inlinehelper/commands.go` -- raise `loadSnapshotCmd` timeout budget, parallelize `ListProposals`/`ListSpecs`, and synchronously reset `m.workDir` to the surviving repo root when `m.workDir` was deleted.
- `internal/tui/inlinehelper/modes.go` -- set `refresh: true` on `actionDoneMsg` when `FinishChange` returns `res.CleanedUp == true`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->
- 2026-12-11 (Pass 1 alignment): `preflightFinishMergeTarget` (`internal/ctxclient/agent_finish_paths.go`) now resolves `ResolveBaseBranch(ctx, mainRoot, "")` before validating `mainBranch` and strictly requires `mainBranch == normalizedBase` (stripping any `origin/` prefix) instead of unconditionally accepting `main`/`master`; this avoids merging into `main` on repos configured with `openspec/config.yaml` `base_branch: release/v2` or `develop` and surfaces the expected base branch on detached HEAD. KEEP strict match against `ResolveBaseBranch`.

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-11 (Pass 1): `intent_gap=0, bad_spec=0, patch=5 (2 high, 2 medium, 1 low), defer=2 (sync git worktree list in Update when workDir missing; EPIPE fallback on MultiWriter stdout), reject=0`; addressed findings:
  1. `internal/tui/inlinehelper/commands.go`: fixed `resolveSurvivingRepoRoot` for `WorkDir: "."` in unlinked CWD via `filepath.Abs`, made `findMainWorktreeRoot` return `""` on failure, and checked `brief.LinkedWorktrees` before walking parent directories for `.git`.
  2. `internal/ctxclient/agent_finish_paths.go`: called `ResolveBaseBranch` before branch validation in `preflightFinishMergeTarget` and required strict match against normalized resolved base branch (with expected branch named on detached HEAD).
  3. `internal/ctxclient/brief.go`: normalized `baseBranchLocal` across merge-tree radar checks via `isBaseBranchName` and extracted `runBriefMergeTreeRadar` to keep `collectLinkedWorktreeBriefsWithOptions` <= 120 LOC.
  4. `internal/ctxclient/sse.go`: tracked owned vs caller-provided `RoundTripper` in `newSSEHTTPClient`, added fallback `&http.Transport{ResponseHeaderTimeout: headerTimeout}` when `http.DefaultTransport` is non-`*http.Transport`, and closed idle connections for local `streamOnce` clients when `sseClient == nil`.
  5. `cmd/ctx/daemon_cmd.go` + tests: trimmed `logPath` in `newDaemonLoggerFor` and expanded scenario tests covering `WorkDir: "."`, external worktree fallback, detached HEAD / `base_branch` rejection / `origin/` stripping, `> 4096` byte & empty SSE non-200 bodies + default `15s` timeout, `os.Pipe()` stdout with pre-existing `daemon.log`, and base-branch `TouchedFiles` skipping / custom config `BuildBrief`.

## Verification Strategy

### Scenario -> Test Mapping

| Capability | OpenSpec Scenario | Target Test |
| --- | --- | --- |
| `brownfield-base-branch-and-ctxignore` | Finish merge preflight accepts develop and configured base_branch | `internal/ctxclient/base_branch_test.go` (`TestPreflightFinishMergeTargetResolveBaseBranch`) |
| `brownfield-base-branch-and-ctxignore` | Archive lineage check recognizes branch archived against develop base | `internal/ctxclient/base_branch_test.go` (`TestWasArchivedInCurrentWorktreeOrBranchDevelopBase`) |
| `brownfield-base-branch-and-ctxignore` | Review diff report uses develop merge-base instead of falling back to HEAD | `internal/ctxclient/base_branch_test.go` (`TestBuildReviewDiffReportDevelopBase`) |
| `brownfield-base-branch-and-ctxignore` | Brief and wave base detection detects conflicts and touched files against develop and custom base_branch | `internal/ctxclient/base_branch_test.go` (`TestBriefAndDetectBaseBranchDevelopAndCustomConfig`) |
| `daemon-self-heal-and-doctor-fix` | Daemon stdout redirected to daemon.log writes each log line once via lumberjack only | `cmd/ctx/daemon_logger_test.go` (`TestNewDaemonLoggerSameFileNoDoubleWrite`) |
| `daemon-self-heal-and-doctor-fix` | Daemon stdout pointing to a separate pipe or terminal writes to both stdout and daemon.log | `cmd/ctx/daemon_logger_test.go` (`TestNewDaemonLoggerDistinctStdoutWritesBoth`) |
| `ctx-cli-and-home` | Stalled SSE response headers trigger timeout and reconnect | `internal/ctxclient/sse_brief_test.go` (`TestStreamEventsResponseHeaderTimeoutReconnects`) |
| `ctx-cli-and-home` | Non-200 SSE response drains capped body and surfaces error text | `internal/ctxclient/sse_brief_test.go` (`TestSSENon200DrainsCappedBodyAndReturnsErrorText`) |
| `ctx-cli-and-home` | BuildBrief runs post-health Hub queries concurrently without data races | `internal/ctxclient/sse_brief_test.go` (`TestBuildBriefParallelHubQueries`) |
| `inline-tui-polish` | TUI snapshot succeeds and loads review items when Hub and brief calls take over 2 seconds | `internal/tui/inlinehelper/cleanup_snapshot_test.go` (`TestLoadSnapshotBudgetAndConcurrentReviewFetch`) |
| `inline-tui-polish` | Finishing and cleaning up the active linked worktree resets m.workDir to the repository root | `internal/tui/inlinehelper/cleanup_snapshot_test.go` (`TestDoneCleanupResetsWorkDirToRepoRoot`) |

### Commands
- `go test -race ./internal/ctxclient/... ./cmd/ctx/... ./internal/tui/inlinehelper/...`
- `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
- `ctx agent arch check --dir .`
