# Tasks: Full-Lifecycle Interactive Operator TUI (`ctx tui`) on Charm v2

## Phase 1: Control-Plane API & Store Additions

- [x] **1.1 Add `EventProposalRejected`, `RejectProposal`, `ListAdmissions`, and `ListAuditEvents` to contracts and store**
  - Update `internal/contracts/contracts.go` (`EventProposalRejected`), `internal/store/interface.go`, `internal/store/memory.go`, and `internal/store/postgres.go`.
  - Verification: `go test -race ./internal/store/...`
- [x] **1.2 Expose `POST /api/v1/proposals/{id}/reject`, `GET /api/v1/admissions`, and `GET /api/v1/audit` via Huma v2**
  - Register operations in `internal/api/server.go` enforcing token auth, `admin` RBAC on proposal reject, exact SHA-256 `409 Conflict` guard, and redacted-only audit output.
  - Verification: `go test -race ./internal/api/...` covering reject happy path, 403 non-admin, 409 stale hash, admissions filtering, and audit filtering.

## Phase 2: Shared `ctxclient` Package (REST, SSE, Git, OpenSpec, Worktree, Agent)

- [x] **2.1 Extract typed HTTP and reconnecting SSE client into `internal/ctxclient/`**
  - Implement typed wrappers for `/health`, `/api/v1/me`, specs (list/get/approve), proposals (list/create/approve/reject), search, sources/sync, admissions (list/record), audit, and `go-sse` `Last-Event-ID` streaming with exponential backoff.
  - Refactor existing `cmd/ctx/main.go` subcommands to reuse `internal/ctxclient` while preserving exact CLI output compatibility.
  - Verification: `go test -race ./internal/ctxclient/...`
- [x] **2.2 Implement native Git, Worktree lifecycle, OpenSpec scaffold/tasks, and Agent command builder in `internal/ctxclient/`**
  - Implement `ListWorktrees`, `PrepareWorktree`, `UpdateWorktreePhase`, `SyncWorktreeContext`, `RemoveWorktree` (with main/dirty guards), `GitStatus`/`GitDiff`/`GitCommit`/`GitMergeTreeCheck`, `ScaffoldOpenSpecChange`, `ParseTasks`/`ToggleTask`, and `BuildAgentCommand` (auto-start `harnessd` + write git-excluded hooks + `*exec.Cmd`).
  - Expose `ctx worktree phase` convenience subcommand alongside existing `ctx worktree prepare`.
  - Verification: `go test -race ./internal/ctxclient/...` using a temporary git repository and linked worktree.

## Phase 3: Charm v2 (`charm.land`) Full-Lifecycle Operator TUI (`internal/tui` + `ctx tui`)

- [x] **3.1 Add Charm v2 dependencies and TUI shell (`app.go`, `theme.go`, `markdown.go`, `keymap.go`, `palette.go`, `modals.go`)**
  - Add `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, and `charm.land/huh/v2` to `go.mod`.
  - Build root `tea.Model` (v2) with `tea.BackgroundColorMsg` adaptive dark/light palette, Glamour v2 renderer, header health/actor/SSE/worktree bar, 6 tabs, responsive split/stacked layout, Lip Gloss v2 composited floating modals and `Ctrl+K` Command Palette, `?` help overlay, offline/degraded mode, and TTY guard in `ctx tui`.
  - Verification: `go test -race ./internal/tui/... ./cmd/harness-hook/...` (confirming `stdlib_guard_test.go` stays green).
- [x] **3.2 Implement `[1] Workbench` tab (SDD Pipeline Stepper, `tasks.md` checklist, Git Status/Diff/Commit/Merge-tree, Phase switch, Drift sync)**
  - Wire full lifecycle pipeline state computation, interactive `tasks.md` progress bar & checkbox toggle, native git diff viewer, Huh v2 commit wizard, merge-tree conflict check, phase switcher, drift sync, and agent handoff trigger.
  - Verification: `go test -race ./internal/tui/... -run TestWorkbench`
- [x] **3.3 Implement `[2] Specs` and `[3] Proposals` tabs with Glamour v2, OpenSpec scaffold/archive, Proposal create wizard, and SHA-256 modals**
  - Add local OpenSpec scaffold wizard, Glamour preview, validate/archive; remote specs list/preview/pin + admin SHA-256 approve with `409 Conflict` auto-reload; proposals filter + Huh v2 Create Proposal wizard (with `422` secret-scan handling) + admin SHA-256 approve/reject modals respecting RBAC.
  - Verification: `go test -race ./internal/tui/... -run 'TestSpecs|TestProposals'`
- [x] **3.4 Implement `[4] Verify & Live`, `[5] Search & Sync`, and `[6] Worktrees` tabs**
  - Wire local `.harness/checks.json` async runner + record admission, Admissions table/details, SSE `Last-Event-ID` live event loop with targeted auto-refresh, redacted Audit table/filter, Context Search + Glamour snippet + Sources sync/republish, and Worktrees prepare/phase/safe-remove + `tea.ExecProcess` agent handoff (`agy`/`codex`/`pigo`).
  - Verification: `go test -race ./internal/tui/... -run 'TestVerify|TestSearch|TestWorktrees'`

## Phase 4: End-to-End Verification

- [x] **4.1 Full repository test, build, and OpenSpec validation**
  - Run `make spec-validate`, `make test`, and `make build`, verifying all binaries compile cleanly and every `Scenario:` in `openspec/changes/ctx-operator-tui/specs/` has automated test coverage.
  - Verification: `make spec-validate && make test && make build`
