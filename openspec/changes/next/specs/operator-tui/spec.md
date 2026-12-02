# Capability: operator-tui

## MODIFIED Requirements

### Requirement: Charm v2 Interactive TUI Workbench, Adaptive Styling, and Command Palette
The `ctx` CLI SHALL provide a `ctx tui` subcommand built in pure Go on the Charm v2 (`charm.land`) ecosystem (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, `charm.land/huh/v2`) organized into three focused top-level workspaces (`[1] Work`, `[2] Team`, `[3] System`) with adaptive 4-tier dark/light theming driven by `tea.BackgroundColorMsg`, a single-line unified top bar that surfaces infrastructure badges only on degradation or drift, border-disciplined split panes using subtle dividers and left-rail focus indicators instead of nested full boxes, a minimal conflict-free core keymap, Glamour v2 Markdown rendering, Lip Gloss v2 composited floating overlays (`Ctrl+K` Command Palette with right-aligned shortcut hints and `w` Worktree Switcher), native terminal text selection (`tea.MouseModeNone`), responsive split-pane layout, and offline degraded mode.

#### Scenario: TUI starts cleanly with three workspaces, single-line quiet top bar, and native terminal mouse selection
- **GIVEN** `control-plane` is healthy and a valid bearer token is supplied via `--token` or `CONTROL_PLANE_TOKEN`
- **WHEN** the operator runs `ctx tui` in an interactive terminal and Bubble Tea v2 reports terminal size and background luminance
- **THEN** the TUI renders a `tea.View` with `MouseMode == tea.MouseModeNone`, adaptive dark/light styling, a single-line unified top bar containing the three workspaces (`[1] Work`, `[2] Team`, `[3] System`) alongside active worktree, phase, and `online` (omitting redundant healthy DB/OpenViking pills and raw SSE sequence counters), border-disciplined split panes, and a compact footer that fits without truncation while never printing the raw bearer token

#### Scenario: Header surfaces concise alert pills only when degraded, offline, or drifted
- **GIVEN** `control-plane` is unreachable, OpenViking is degraded, or the active worktree has `spec_drifted = true`
- **WHEN** the TUI renders the header bar
- **THEN** the header explicitly displays the relevant alert indicator (`offline`, `OV degraded`, `PG err`, or `DRIFT`) and remains fully functional for local SDD workflows when offline

#### Scenario: Core keymap avoids cross-workspace conflicts and Command Palette exposes secondary actions
- **GIVEN** `ctx tui` is open on any of the three workspaces
- **WHEN** the operator presses `1`-`3`, `w`, `a`, `n`, or opens `Ctrl+K` to search for a secondary action (such as `phase`, `checks`, `merge`, `archive`, or `default agent`)
- **THEN** global shortcuts behave consistently across workspaces without conflicting key meanings, and `Ctrl+K` filters and executes matching lifecycle and admin actions via a Lip Gloss v2 composited overlay

#### Scenario: Non-interactive terminal exits with guidance for ctx tui
- **GIVEN** standard input or standard output is not attached to a TTY
- **WHEN** `ctx tui` is invoked outside headless test mode
- **THEN** `ctx tui` exits with a non-zero status and an error message directing the caller to scripted `ctx` subcommands

## ADDED Requirements

### Requirement: Guided Next-Step Action Bar and Branch-Aware Active Change Resolution
The `[1] Work` workspace and `ctx next` command SHALL share a deterministic next-step engine (`ctxclient.ComputeNextStep`) that resolves the active OpenSpec change from `session.SpecSlug`, then the active git branch/worktree name, then the most recently modified active change, and presents a single actionable **Next Step** executable with `Enter` in the TUI or `--run` in the CLI.

#### Scenario: Active OpenSpec change resolves from branch or worktree name when SpecSlug is empty
- **GIVEN** a repository with multiple active changes (`add-bubbletea-tui`, `next`) and a worktree on branch `feat/next` whose `.context/session.json` has an empty `spec_slug`
- **WHEN** `[1] Work` or `ctx next` resolves the active change
- **THEN** the system selects `openspec/changes/next` instead of alphabetically falling back to `add-bubbletea-tui`

#### Scenario: Next Step bar recommends and executes advancing from valid spec to implement phase
- **GIVEN** an active worktree in `phase = spec` whose active OpenSpec change has authored content and passes `openspec.ValidateChange`
- **WHEN** the operator views `[1] Work` and triggers the Next Step action (`Enter`)
- **THEN** the Next Step bar displays advancing to `implement`, validates the OpenSpec change, switches `.context/session.json` to `phase = implement`, refreshes `.context/brief.md`, and updates the next recommendation to implementation

#### Scenario: Spec drift takes top priority in the Next Step bar
- **GIVEN** an active worktree flagged with `spec_drifted = true`
- **WHEN** `ComputeNextStep` evaluates the worktree state
- **THEN** the highest-priority Next Step is `sync_drift` prompting the operator to synchronize `.context/` before further edits

### Requirement: One-Step Feature Start and Quick Worktree Switcher
The system SHALL provide a single-step feature start workflow (`n` in `[1] Work` and `ctx start <slug>` in CLI) that accepts a feature name/slug (and optional short summary) to create a linked `feat/<slug>` worktree in `phase = spec` and scaffold a valid `openspec/changes/<slug>/` skeleton in one action, alongside a floating Quick Worktree Switcher (`w`) accessible from any workspace.

#### Scenario: One-step feature start creates worktree and valid OpenSpec change
- **GIVEN** a git repository with `openspec/config.yaml`
- **WHEN** the developer invokes `ctx start simplify-ux --why "Reduce workflow friction"` or submits the 1-step New Feature modal (`n`) in `[1] Work`
- **THEN** the system creates the linked worktree `.worktrees/feat-simplify-ux` on branch `feat/simplify-ux` in `phase = spec` with `spec_slug = simplify-ux` and scaffolds `openspec/changes/simplify-ux/{proposal.md,design.md,tasks.md,specs/simplify-ux/spec.md}` passing `openspec.ValidateChange`

#### Scenario: Quick Worktree Switcher changes active worktree without leaving current flow
- **GIVEN** a repository with two or more linked worktrees
- **WHEN** the operator presses `w`, selects another worktree, and presses `Enter`
- **THEN** the TUI closes the floating switcher overlay, activates the selected worktree, reloads its local changes, git status, and checks plan, and updates the header and `[1] Work` view

### Requirement: One-Key Default Agent Launch and Non-Secret Local UX Preferences
The system SHALL persist non-secret developer UX preferences (`default_agent`, `control_plane_url`, `worktree_parent_dir`) in a local configuration file (`~/.config/sdd-harness/config.json`, overridable via `SDD_CONFIG_PATH`), launch the saved default agent in one keypress (`a`) without prompting a redundant picker modal, and NEVER persist bearer tokens or secrets to disk.

#### Scenario: Pressing a launches the configured default agent immediately via tea.ExecProcess
- **GIVEN** local preferences configure `default_agent = "codex"` (or built-in default `"agy"`)
- **WHEN** the operator presses `a` on `[1] Work`
- **THEN** `ctx tui` wires `harnessd` and git-excluded hooks and hands terminal control to the configured default agent via `tea.ExecProcess` immediately without opening an intermediate agent-selection modal

#### Scenario: Changing default agent via Command Palette persists preference without saving secrets
- **GIVEN** `SDD_CONFIG_PATH` points to a temporary config path and `CONTROL_PLANE_TOKEN` is set in memory
- **WHEN** the operator selects `Change Default Agent` in `Ctrl+K` and picks `pigo`
- **THEN** the config file is written with `"default_agent": "pigo"`, subsequent `a` presses launch `pigo`, and the raw bearer token does not appear anywhere in the written config file

### Requirement: Unified Team and System Workspaces with Ergonomic CLI Entrypoints
The `[2] Team` workspace SHALL unify pending governance review (`Proposals` and `Remote Specs` with a pending count badge on the tab) and `Context Search` while preserving RBAC and exact SHA-256 approval/rejection modals, `[3] System` SHALL host `Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, and `Sources`, and the `ctx` CLI SHALL default to launching `ctx tui` when invoked with no arguments in an interactive TTY while providing `ctx start`, `ctx next`, `ctx go`, and a unified default `CONTROL_PLANE_URL` (`http://127.0.0.1:8799`).

#### Scenario: Team tab displays pending governance count and unifies proposals, search, and remote specs
- **GIVEN** two `pending` team proposals exist on `control-plane`
- **WHEN** the operator opens `ctx tui` and switches to `[2] Team`
- **THEN** the tab bar shows a pending count badge `[2] Team (2)`, `[2] Team` provides `Queue`, `Search`, and `Remote Specs` sub-views with Glamour rendering and admin SHA-256 approve/reject confirmation modals, and `[3] System` exposes `Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, and `Sources`

#### Scenario: CLI provides ctx start, ctx next --json, ctx go, and unified default port without breaking legacy commands
- **GIVEN** `ctx` is compiled with no `CONTROL_PLANE_URL` environment variable set
- **WHEN** a user runs `ctx next --json` inside a worktree or inspects the default CLI configuration
- **THEN** `ctx` uses `http://127.0.0.1:8799` as the default control-plane URL, `ctx next --json` outputs valid JSON describing the current `NextStep`, `ctx` with no args in non-TTY prints concise usage instead of hanging, and all existing subcommands (`status`, `sync`, `search`, `spec`, `proposal`, `worktree`, `chat`, `tui`) remain operational
