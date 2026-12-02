# Tasks: Simplified Guided UX for Operator TUI and `ctx` CLI

## Phase 1: Shared Preferences, Active Change Resolver, and Guided Workflow Engine (`internal/ctxclient`)

- [x] **1.1 Add non-secret local UX preferences (`internal/ctxclient/config.go`)**
  - Implement `UserConfig` (`default_agent`, `control_plane_url`, `worktree_parent_dir`) loaded/saved at `$XDG_CONFIG_HOME/sdd-harness/config.json` (overridable via `SDD_CONFIG_PATH`), with precedence `flag > env > config > default` (`http://127.0.0.1:8799`, `agy`) and strict exclusion of tokens/secrets.
  - Verification: `go test -race ./internal/ctxclient/... -run TestUserConfig`
- [x] **1.2 Implement branch-aware active change resolver, `ComputeNextStep`, and 1-step `StartFeature` (`internal/ctxclient/workflow.go`)**
  - Implement `ResolveActiveChange` (`SpecSlug` -> branch/worktree slug match -> most recently modified active change), `ComputeNextStep` (covering `sync_drift`, `start_feature`, `fix_spec`, `write_spec`, `advance_implement`, `launch_agent`, `run_checks`, `commit_changes`, `archive_change`), and `StartFeature` (linked `feat/<slug>` worktree in `phase=spec` + valid `openspec/changes/<slug>/` scaffold).
  - Verification: `go test -race ./internal/ctxclient/... -run 'TestResolveActiveChange|TestComputeNextStep|TestStartFeature'`

## Phase 2: Streamlined 3-Workspace Operator TUI (`internal/tui`)

- [x] **2.1 Refactor theme, single-line top bar, border-disciplined layout, conflict-free keymap, and `tea.MouseModeNone` (`theme.go`, `app.go`, `keymap.go`, `palette.go`, `modals.go`)**
  - Calibrate 4-tier dark/light palette in `theme.go` with left-rail focus indicator and subtle dividers (reserving rounded boxes for floating overlays only).
  - Consolidate 6 tabs + 3-row chrome stack into a single-line top bar (`[1] Work`, `[2] Team` with pending count badge, `[3] System` + compact worktree/phase/alert status).
  - Set `v.MouseMode = tea.MouseModeNone` for clean terminal copy-paste, trim footer to concise non-truncated core shortcuts, show right-aligned shortcuts in `Ctrl+K` Command Palette, add floating `w` Quick Worktree Switcher, 1-step `n` New Feature modal, `a` one-key default agent launch, and `Ctrl+K` `Change Default Agent` command.
  - Verification: `go test -race ./internal/tui/... -run 'TestThreeWorkspace|TestQuietHeader|TestMouseModeNone|TestWorktreeSwitcher|TestOneKeyAgent'`
- [x] **2.2 Implement `[1] Work` with interactive Next Step bar, `[2] Team` unified hub, and `[3] System` diagnostics (`tab_work.go`, `tab_team.go`, `tab_system.go`)**
  - Wire `[1] Work` Next Step callout (`Enter` execution for drift sync, spec->implement advance, agent launch, checks, commit, archive) and `Tasks / Files / Spec` sub-views.
  - Wire `[2] Team` (`Queue`, `Search`, `Remote Specs`) preserving RBAC and SHA-256 approve/reject modals.
  - Wire `[3] System` (`Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, `Sources`) preserving SSE `Last-Event-ID` reconnect and offline resilience.
  - Verification: `go test -race ./internal/tui/...`

## Phase 3: Ergonomic `ctx` CLI Entrypoints and Full Verification (`cmd/ctx`)

- [x] **3.1 Wire no-arg TTY default-to-TUI, `ctx start`, `ctx next`, `ctx go`, and unified `8799` default URL in `cmd/ctx/main.go`**
  - Add `StartCmd`, `NextCmd` (`--run`, `--json`), `GoCmd` alias, TTY-aware no-arg entrypoint, and `UserConfig` integration while keeping every existing subcommand backward-compatible.
  - Remove placeholder `openspec/changes/next/specs/next/` directory so only the `operator-tui` delta spec remains in this change.
  - Verification: `go test -race ./cmd/ctx/...`
- [x] **3.2 Full repository verification and stdlib guard check**
  - Run `make spec-validate`, `make test`, and `make build`, confirming every OpenSpec `Scenario:` has automated test coverage and `cmd/harness-hook/stdlib_guard_test.go` stays green.
  - Verification: `make spec-validate && make test && make build`
