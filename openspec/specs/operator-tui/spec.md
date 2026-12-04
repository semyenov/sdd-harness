# Capability: operator-tui

## Requirements

### Requirement: Charm v2 Interactive TUI Workbench, Adaptive Styling, and Command Palette
The `ctx` CLI SHALL provide a `ctx tui` subcommand built in pure Go on the Charm v2 (`charm.land`) ecosystem (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, `charm.land/huh/v2`) that launches a full-screen keyboard-driven workbench with six top-level tabs (`Workbench`, `Specs`, `Proposals`, `Verify`, `Search`, `Worktrees`), adaptive dark/light theming driven by `tea.BackgroundColorMsg`, Glamour v2 Markdown rendering, Lip Gloss v2 composited floating overlays including a `Ctrl+K` Command Palette, responsive split-pane layout, and offline degraded mode.

#### Scenario: TUI starts cleanly against a reachable control-plane with adaptive Charm v2 styling
- **GIVEN** `control-plane` is running and a valid bearer token is supplied via `--token` or `CONTROL_PLANE_TOKEN`
- **WHEN** the operator runs `ctx tui` in an interactive terminal and Bubble Tea v2 reports terminal size and background luminance (`tea.BackgroundColorMsg`)
- **THEN** the TUI renders a `tea.View` with adaptive dark or light palette, header health indicators (`control-plane`, PostgreSQL, OpenViking), authenticated actor name and role, SSE connection status, active worktree/phase pill, and the six selectable tabs without printing or logging the raw bearer token

#### Scenario: Command Palette filters and executes lifecycle actions via composited overlay
- **GIVEN** `ctx tui` is open on any tab
- **WHEN** the operator presses `Ctrl+K`, types a partial action query (such as `phase` or `checks`), and presses `Enter`
- **THEN** the TUI renders the Command Palette as a Lip Gloss v2 composited layer over the active screen, filters matching lifecycle actions live, and triggers the selected action

#### Scenario: TUI degrades gracefully when control-plane is offline
- **GIVEN** `control-plane` is unreachable or returns a connection error
- **WHEN** the operator runs `ctx tui`
- **THEN** the TUI opens with an offline status indicator instead of crashing, permits full local SDD workflow operations (OpenSpec authoring/validation/archiving, `tasks.md` tracking, git status/diff/commit, `.harness/checks.json`, worktree management, and agent launch), and allows retrying the connection via the refresh shortcut

#### Scenario: Non-interactive terminal exits with guidance
- **GIVEN** standard input or standard output is not attached to a TTY
- **WHEN** `ctx tui` is invoked outside headless test mode
- **THEN** `ctx tui` exits with a non-zero status and an error message directing the caller to scripted `ctx` subcommands

### Requirement: End-to-End SDD Workbench Pipeline, Tasks Tracking, and Native Git Controls
The `Workbench` tab SHALL display an end-to-end SDD lifecycle pipeline stepper (`Spec -> Approve -> Implement -> Verify -> Review -> Archive`) for the active worktree, interactive `tasks.md` checklist and progress tracking, native `git status` / `git diff` / stage-and-commit / `git merge-tree` conflict preview, worktree SDD phase switching (`spec` / `implement` / `review`), and one-key `.context/` synchronization to clear spec drift.

#### Scenario: Workbench renders live SDD pipeline state and toggles tasks.md progress
- **GIVEN** an active worktree bound to an OpenSpec change containing `tasks.md` with unchecked and checked items
- **WHEN** the operator opens the `Workbench` tab and toggles a task item in the Tasks panel
- **THEN** `ctx tui` updates the corresponding checkbox line in `tasks.md`, recalculates the completion progress bar, and updates the SDD pipeline stepper state

#### Scenario: Operator switches worktree SDD phase and resolves spec drift from the Workbench
- **GIVEN** a worktree currently in `phase = spec` or flagged with `spec_drifted = true`
- **WHEN** the operator invokes phase switch (`p`) selecting `implement` (or `review`) or invokes sync context (`d`)
- **THEN** `ctx tui` updates `.context/session.json` and re-materializes `.context/{brief.md,spec.md}` with the latest spec SHA-256 and cleared drift flag without corrupting git status

#### Scenario: Operator inspects git diff, previews merge conflicts, and commits via native git
- **GIVEN** the active worktree has modified files
- **WHEN** the operator views the Git panel, selects a changed file, runs merge conflict preview (`m`), or submits the Commit wizard (`g`)
- **THEN** `ctx tui` invokes native `git` with explicit argument slices (`git status --porcelain=v1`, `git diff`, `git merge-tree --write-tree`, `git add`/`git commit`), displays colored diff or conflict results in the viewport, and refreshes worktree status

### Requirement: Local OpenSpec Authoring, Validation, Archiving, and Remote SHA-256 Spec Approval
The `Specs` tab SHALL support a local OpenSpec mode for scaffolding new OpenSpec changes, rendering change Markdown with Glamour v2, validating via `openspec.ValidateAllActive`/`ValidateChange`, and archiving via `openspec.ArchiveChange`, alongside a remote Specs mode listing `GET /api/v1/specs`, rendering Markdown bodies, pinning specs to the active worktree, and requiring an explicit SHA-256 and revision confirmation modal for `admin` approvals.

#### Scenario: Operator scaffolds, validates, and archives a local OpenSpec change inside Specs tab
- **GIVEN** a repository with `openspec/config.yaml`
- **WHEN** the operator triggers new change (`n`) in local OpenSpec mode supplying a change slug, capability name, and summary, then runs validate (`v`) and confirms archive (`x`)
- **THEN** `ctx tui` scaffolds `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<capability>/spec.md}` that passes `openspec.ValidateChange`, displays Glamour-rendered Markdown and validation results, and archives the change into `openspec/specs/` and `openspec/changes/archive/` upon confirmation

#### Scenario: Admin approves a remote spec via explicit SHA-256 confirmation modal
- **GIVEN** an authenticated `admin` selects a draft or drifted remote specification with `revision = 3` and `current_sha256 = H3`
- **WHEN** the admin triggers approve (`A`) and confirms the modal displaying `slug`, `revision = 3`, and full `H3`
- **THEN** `ctx tui` sends `POST /api/v1/specs/{slug}/approve` with `expected_sha256 = H3` and `expected_revision = 3`, updates the spec status to `approved`, and displays a confirmation banner

#### Scenario: Concurrent spec update surfaces conflict and reloads latest hash
- **GIVEN** an `admin` confirms approval for a specification whose revision has changed on `control-plane`
- **WHEN** `POST /api/v1/specs/{slug}/approve` returns HTTP `409 Conflict`
- **THEN** `ctx tui` closes the modal with a clear conflict notice and reloads the latest specification revision and SHA-256 so stale content cannot be approved

### Requirement: Team Proposal Creation, Review, and SHA-256 Approve or Reject
The `Proposals` tab SHALL list team proposals with status filtering (`pending`, `approved`, `rejected`, `all`), render sanitized Markdown bodies via Glamour v2 alongside `blob_sha256`, allow non-viewer actors to compose and submit new proposals (`POST /api/v1/proposals`) with fail-closed secret-scan error handling, and allow `admin` actors to approve or reject pending proposals via explicit SHA-256 confirmation modals.

#### Scenario: Member submits a new team proposal and sees fail-closed secret feedback on violation
- **GIVEN** an authenticated `member` or `admin` opens the Create Proposal wizard (`n`) in the `Proposals` tab
- **WHEN** the actor submits a valid proposal (or submits text containing a secret rejected with HTTP `422`)
- **THEN** `ctx tui` calls `POST /api/v1/proposals`, adds the newly created `pending` proposal to the list on success, or displays the HTTP `422` secret-scan rejection notice without crashing or discarding the draft

#### Scenario: Admin approves a pending proposal from the TUI
- **GIVEN** an authenticated `admin` selects a `pending` proposal with `blob_sha256 = P1`
- **WHEN** the admin triggers approve (`A`) and confirms the SHA-256 modal
- **THEN** `ctx tui` calls `POST /api/v1/proposals/{id}/approve` with `expected_sha256 = P1`, refreshes the list, and confirms publication to shared team context

#### Scenario: Admin rejects a pending proposal with an optional reason
- **GIVEN** an authenticated `admin` selects a `pending` proposal with `blob_sha256 = P1`
- **WHEN** the admin triggers reject (`X`), enters a rejection reason, and confirms the SHA-256 modal
- **THEN** `ctx tui` calls `POST /api/v1/proposals/{id}/reject` with `expected_sha256 = P1` and the reason, transitions the proposal to `rejected`, and keeps it excluded from shared team context

#### Scenario: Non-admin actor cannot invoke proposal or spec approval actions
- **GIVEN** an authenticated `member` or `viewer` opens the `Specs` or `Proposals` tab
- **WHEN** the actor views or presses approve/reject keybindings
- **THEN** mutating governance actions are marked unavailable for the actor's role and no approval or rejection request is sent

### Requirement: Local Verification Runner, Admissions, Live SSE Stream, and Redacted Audit
The `Verify` tab MUST support running `.harness/checks.json` steps asynchronously inside the active worktree (and optionally recording a `control-plane` admission), displaying recent Stop-gate admissions (`GET /api/v1/admissions`), streaming real-time SSE events from `GET /api/v1/events` with `Last-Event-ID` replay and exponential-backoff reconnection, and inspecting redacted hook audit telemetry (`GET /api/v1/audit`).

#### Scenario: Operator runs local .harness/checks.json steps inside Verify tab
- **GIVEN** the active worktree contains `.harness/checks.json` defining deterministic check steps
- **WHEN** the operator triggers run checks (`t`)
- **THEN** `ctx tui` executes the steps asynchronously via `harness.RunChecks`, displays per-step pass/fail badges, exit codes, durations, and scrollable command output, and allows recording an admission against the current git `HEAD` and pinned spec SHA when online

#### Scenario: Live SSE event updates Verify feed and triggers targeted refresh
- **GIVEN** `ctx tui` is connected to `GET /api/v1/events`
- **WHEN** `control-plane` emits a `spec.updated`, `proposal.created`, `proposal.rejected`, or `admission.recorded` SSE event
- **THEN** the event appears immediately in the live event feed with its sequence number, kind, and summary, and the corresponding Specs, Proposals, or Admissions view refreshes automatically

#### Scenario: SSE reconnects with Last-Event-ID after transient disconnect
- **GIVEN** `ctx tui` has received events up to `seq = 10`
- **WHEN** the SSE stream drops and `control-plane` emits `seq = 11` before reconnection
- **THEN** the TUI displays a reconnecting status indicator, reconnects sending `Last-Event-ID: 10`, and appends event `11` without duplicating events `1..10`

#### Scenario: Admissions and Audit views inspect details without exposing secrets
- **GIVEN** recorded admissions with per-step check results and redacted hook audit events exist in `control-plane`
- **WHEN** the operator switches to the `Admissions` or `Audit` sub-view and selects an entry
- **THEN** the detail pane renders check pass/fail outcomes, durations, hook decisions, paths, and SHA-256 hashes while never displaying raw secrets, bearer tokens, or unredacted prompts

### Requirement: Interactive Context Search and Source Synchronization
The `Search` tab SHALL provide interactive querying against `GET /api/v1/search` with zone filtering (`all`, `confirmed`, `team`) and Glamour snippet inspection, alongside a registered sources panel (`GET /api/v1/sources`) allowing non-viewer actors to trigger per-source sync, full sync, or confirmed OpenViking republish (`POST /api/v1/sources/sync`).

#### Scenario: Operator searches team and confirmed materials with zone filter
- **GIVEN** active materials exist in `confirmed` and `team` zones
- **WHEN** the operator enters a query (such as an exact ticket ID or Russian search terms), selects zone `confirmed`, and submits
- **THEN** `ctx tui` calls `GET /api/v1/search` with the query and `zone=confirmed` and displays ranked hits with title, zone, `viking_uri`, `source_version`, and Glamour-rendered snippet preview

#### Scenario: Non-viewer triggers source sync and confirmed OpenViking republish
- **GIVEN** an authenticated `admin` or `member` views registered Git and Confluence sources
- **WHEN** the actor triggers sync on a selected source or confirms OpenViking republish in the confirmation modal
- **THEN** `ctx tui` sends `POST /api/v1/sources/sync` with the matching payload and displays queued or republished status feedback

### Requirement: Git Worktree Lifecycle, Safe Cleanup, and Interactive Agent Session Handoff
The `Worktrees` tab SHALL discover git worktrees via native `git worktree list --porcelain`, enrich each worktree with `.context/session.json`, `.context/brief.md` drift status, and dirty file counts, provide Huh v2 wizards to prepare new SDD-bound worktrees and switch phases, safely remove finished worktrees via native `git worktree remove`, and launch interactive agents (`agy`, `codex`, `pigo`) via full-screen `tea.ExecProcess` handoff.

#### Scenario: Worktrees view shows SDD phase, pinned spec, dirty state, and drift warning
- **GIVEN** a git repository with a linked worktree containing `.context/session.json` and `.context/brief.md` with a `SPEC DRIFT DETECTED` warning
- **WHEN** the operator opens the `Worktrees` tab
- **THEN** the TUI lists the worktree using native `git worktree list --porcelain` and displays its branch, SDD phase, pinned spec slug, dirty count, and drift indicator without modifying git state

#### Scenario: Operator prepares a new SDD worktree from the TUI wizard
- **GIVEN** the operator opens the prepare worktree wizard (`n`) in the `Worktrees` tab
- **WHEN** the operator enters a branch name, base ref, SDD phase, and optional spec slug and submits
- **THEN** `ctx tui` creates the worktree via native `git worktree add`, writes `.context/{brief.md,spec.md,session.json}` with `.git/info/exclude`, and refreshes the worktrees list

#### Scenario: Launching an agent suspends TUI via tea.ExecProcess, wires hooks, and resumes on exit
- **GIVEN** the operator selects a worktree in the `Worktrees` or `Workbench` tab and triggers launch agent (`c`) choosing `agy`, `codex`, or `pigo`
- **WHEN** the launch is confirmed
- **THEN** `ctx tui` ensures `harnessd` is running, writes git-excluded worktree hook config for the chosen agent, hands terminal control to the agent via `tea.ExecProcess`, and cleanly restores the TUI and refreshes worktree, git, tasks, and verification state when the agent process exits

#### Scenario: Safe worktree removal guards against deleting the main or dirty worktree
- **GIVEN** a repository with a linked worktree
- **WHEN** the operator triggers remove worktree (`D`) on a clean linked worktree (or attempts to remove the main or dirty worktree)
- **THEN** `ctx tui` blocks removal of the main worktree, warns on uncommitted changes before requiring explicit confirmation, and removes confirmed linked worktrees via native `git worktree remove`

### Requirement: Stdlib Isolation of Harness Hook Binary
Adding `ctx tui` and Charm v2 (`charm.land/*`) dependencies MUST NOT introduce any third-party imports into `cmd/harness-hook`, `internal/hookwire`, or `internal/adapters/*`.

#### Scenario: Harness hook remains Go standard library only
- **GIVEN** `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, and `charm.land/huh/v2` are added to `go.mod` for `ctx tui`
- **WHEN** `go test ./cmd/harness-hook/...` runs
- **THEN** `stdlib_guard_test.go` passes confirming `cmd/harness-hook` imports only Go standard library packages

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

# Capability: operator-tui

## ADDED Requirements

### Requirement: Task-Centric Home Screen, Stage Pipeline, and Predictable Navigation
The `ctx tui` application SHALL open directly into a task-centric workspace displaying an always-visible list of active tasks and worktrees, an explicit SDD stage pipeline (`Task -> Spec -> Implement -> Verify -> Done`), contextual labeled actions for transitioning between stages, single-level workspace views (`Chat`, `Spec & Tasks`, `Files & Checks`), mouse click/scroll support, and predictable `Enter` behavior that acts on the focused element rather than invoking an unrelated global shortcut.

#### Scenario: Opening TUI immediately shows active tasks, stages, and linked task badges
- **GIVEN** a repository with one or more linked worktrees or tasks bound to task keys and SDD phases
- **WHEN** the developer launches `ctx tui`
- **THEN** the home screen displays all active tasks in the left rail with their stage badge, linked task key, checklist progress, and active worktree indicator alongside the stage pipeline bar and contextual actions

#### Scenario: Predictable keyboard and mouse navigation without hidden sub-tabs
- **GIVEN** `ctx tui` is open on the Tasks workspace
- **WHEN** the developer clicks a task in the left rail or selects it with arrow keys and presses `Enter`, or clicks between `Chat`, `Spec & Tasks`, and `Files & Checks`
- **THEN** the TUI switches focus or activates the selected task/view directly without relying on `[` / `]` sub-tab cycling or triggering an unexpected global `Next Step`

### Requirement: Embedded In-TUI Agent Chat Without External Terminal Switch
The `ctx tui` application MUST execute agent turns (`agy`, `codex`, `pigo`) inside an embedded `Chat` view with live streaming output, per-task conversation persistence, and cancellation support without suspending the TUI or forcing the developer into an external CLI chat session.

#### Scenario: Developer chats with agent inside TUI during spec and implementation
- **GIVEN** an active task worktree in `ctx tui` and a configured agent CLI (`agy`, `codex`, or `pigo`)
- **WHEN** the developer enters a prompt in the embedded `Chat` composer and submits it
- **THEN** `ctx tui` prepares worktree hooks and MCP configs, streams agent response chunks and tool status directly into the `Chat` viewport without calling `tea.ExecProcess`, persists the conversation ID for the task, and refreshes local tasks/spec/git state upon completion

#### Scenario: Developer switches views or cancels an active agent turn inside TUI
- **GIVEN** an embedded agent turn is currently streaming in the `Chat` view
- **WHEN** the developer switches to `Spec & Tasks` or `Files & Checks`, or triggers cancel
- **THEN** the TUI remains responsive, preserves the streamed transcript across views, and cleanly terminates the child process on cancellation

### Requirement: Managed Multi-Repository Portfolio, Task Linkage, and Task Authoring
The `ctx tui` application and `ctxclient` SHALL support managing an arbitrary configured set of repositories (`analytics`, `architecture`, and `code` roles), surfacing the describing task(s) bound to each repository in the workspace overview, creating or linking tasks inside any managed repository with explicit task linkage metadata, transliterating Cyrillic titles safely into valid slugs, and adding checklist items directly to `tasks.md`.

#### Scenario: TUI lists managed repositories alongside each repository's describing task
- **GIVEN** `UserConfig` or `.harness/workspace.json` configures multiple repositories across `analytics`, `architecture`, and `code` roles, each linked to a describing task
- **WHEN** the developer opens `ctx tui`
- **THEN** the left rail surfaces the managed repositories and their linked tasks with repository role tags, task keys, stage badges, and progress so the developer sees which task describes each repository

#### Scenario: Creating a task with a Cyrillic title and external ticket linkage succeeds
- **GIVEN** the developer opens the New Task modal in `ctx tui`
- **WHEN** the developer enters a Cyrillic title, an optional external task key (such as `RISKINT-168`), and selects a managed repository (`code`, `analytics`, or `architecture`)
- **THEN** `ctxclient` transliterates the title into a valid kebab-case slug, creates the task/OpenSpec structure in the selected repository, persists `task_key`, `task_repo_name`, `task_repo_role`, `task_repo_path`, and `task_doc_path` in `.context/session.json`, and displays the linked task immediately in the TUI

#### Scenario: Developer adds and toggles checklist items in tasks.md inside the TUI
- **GIVEN** an active OpenSpec change displayed in the `Spec & Tasks` view
- **WHEN** the developer triggers Add Task Item with a description and toggles a task item
- **THEN** `ctx tui` appends the new `- [ ]` item to `tasks.md`, toggles completion state accurately, and updates the task progress counter in both the left rail and detail view

### Requirement: Guided Transition from Analytics/Architecture Task to Code Implementation
The `ctx tui` application SHALL provide an explicit transition action that moves a task from task/spec authoring (including tasks created in `analytics` or `architecture` repositories) into active code implementation with validated OpenSpec artifacts and materialized task context.

#### Scenario: Transitioning an analytics or architecture task into code implementation
- **GIVEN** a task created inside a configured `analytics` or `architecture` repository with linked task metadata and documentation
- **WHEN** the developer invokes the transition to implementation from the TUI stage bar
- **THEN** `ctx tui` creates or activates the corresponding linked worktree in the `code` repository, preserves the task linkage (`task_key`, `task_repo_role`, `task_doc_path`, `task_uri`) in `.context/session.json`, materializes the linked task document and available context pack into `.context/materials/`, and transitions the workspace ready for implementation inside the embedded chat

#### Scenario: Transitioning a code task from spec phase to implement phase validates OpenSpec
- **GIVEN** a code worktree in `phase = spec` with an active OpenSpec change
- **WHEN** the developer triggers `Move to Implement` in the TUI stage bar
- **THEN** `ctx tui` validates the OpenSpec change, blocks the transition with actionable issues if invalid, or switches `.context/session.json` to `phase = implement` and updates the stage pipeline when valid

# Capability: operator-tui

## MODIFIED Requirements

### Requirement: Charm v2 Interactive TUI Workbench, Adaptive Styling, and Command Palette

`ctx tui` SHALL open a full-screen Go and Charm v2 task workspace with
adaptive terminal styling, readable Markdown, keyboard navigation, and mouse
activation and scrolling. This requirement and the task workspace below govern
screen names, layout, navigation, and shortcuts throughout `operator-tui`.
The visible Commands control and Ctrl+K SHALL open one searchable command
palette on any screen. The footer SHALL show bindings for the focused control.

#### Scenario: Operator finds a destination while working on a task

- **GIVEN** a task is open in Spec & Tasks
- **WHEN** the operator invokes Commands, searches for Audit, and activates the result
- **THEN** the TUI opens Audit directly
- **AND** back navigation restores the task, view, focus, and scroll position

#### Scenario: Forms own their input and confirmation

- **GIVEN** the operator is editing a form or a palette query
- **WHEN** the operator types printable characters, navigates the form, or presses Esc
- **THEN** the form receives those characters as text, navigation stays within the form, and Esc returns one level
- **AND** Enter activates only the focused input or control

#### Scenario: Local work remains available offline

- **GIVEN** control-plane is unreachable
- **WHEN** the operator starts `ctx tui` in a terminal
- **THEN** the task workspace opens, explains the offline status on remote actions, and supports local task, OpenSpec, Git, and check operations
- **AND** the operator can retry the connection from Commands

#### Scenario: Non-interactive invocation provides guidance

- **GIVEN** standard input or output is not attached to a TTY
- **WHEN** the operator invokes `ctx tui` outside headless test mode
- **THEN** the command exits non-zero with guidance to use scripted `ctx` commands

### Requirement: Task-Centric Home Screen, Stage Pipeline, and Predictable Navigation

The TUI SHALL present a task list and a task detail with a title, repository,
branch, current stage, and one recommended action when applicable. It SHALL
show Chat, Spec & Tasks, and Files & Checks as visible peer controls. Spec &
Tasks SHALL expose documents, validation issues, and checklist editing. Files
& Checks SHALL expose local changed files, diffs, and checks. The task list
SHALL show available ticket linkage, repository, stage, checklist progress,
and active agent state.

#### Scenario: Startup selects the launch worktree

- **GIVEN** linked worktrees exist in managed repositories
- **WHEN** `ctx tui` starts in one of those worktrees
- **THEN** the task for that worktree opens with its identity and primary action
- **AND** starting at the repository root focuses the task list

#### Scenario: Operator activates a row or a button

- **GIVEN** task A is open and the task-list cursor can move to task B
- **WHEN** the operator moves the cursor to task B and presses Enter or clicks task B
- **THEN** either activation opens task B and restores its saved view
- **AND** navigation alone keeps task A open
- **AND** the primary action runs only if the operator activates that control

#### Scenario: Compact layout preserves navigation

- **GIVEN** the operator has opened a document or scrolled a task view
- **WHEN** the terminal narrows, the operator opens Tasks and returns to the same task, and the terminal widens
- **THEN** the TUI renders one pane at a time when compact and a side-by-side layout when space allows
- **AND** the active task, view, and scroll position are preserved

#### Scenario: Operator opens validation and check details

- **GIVEN** the active OpenSpec change contains a validation issue and the selected worktree has a failing check
- **WHEN** the operator selects the issue and then opens the failing check in Files & Checks
- **THEN** the TUI exposes the affected document and the failing command output in the respective views

### Requirement: Guided Next-Step Action Bar and Branch-Aware Active Change Resolution

The primary action SHALL use `ctxclient.ComputeNextStep` with the selected
task's state. Active OpenSpec resolution SHALL use the session slug, the
branch or worktree name, then the most recently modified active change.
The TUI SHALL show the action and its reason and invoke the existing workflow
for that target. It SHALL use distinct states for readiness to archive and
confirmed completion.

#### Scenario: Ready specification advances to implementation

- **GIVEN** the current task is in `spec` and its authored change passes validation
- **WHEN** the operator activates Start Implementation
- **THEN** the TUI revalidates the change, sets the phase to `implement`, refreshes the context brief, and opens Chat
- **AND** if revalidation fails, it keeps the phase at `spec` and opens the validation issues

#### Scenario: Drift takes precedence within its originating worktree

- **GIVEN** task A has spec drift and task B is ready for implementation
- **WHEN** task A's refresh completes after the operator switches to task B
- **THEN** A's recommended action is context synchronization and B's is Start Implementation
- **AND** the late result leaves task B's snapshot and focus intact

#### Scenario: Verification and archive have distinct outcomes

- **GIVEN** the operator runs checks for a task with an active change
- **WHEN** a check fails or the workflow later recommends archive
- **THEN** failure output is available in Files & Checks, and an archive recommendation is labeled Ready to Archive
- **AND** a successful archive marks the originating task Completed

### Requirement: One-Step Feature Start and Quick Worktree Switcher

New Task SHALL be accessible from the task list and the command palette.
It SHALL collect a title, a selected repository, and optional ticket linkage,
and display the normalized branch or destination before submission. The
palette SHALL offer a worktree switcher across managed repositories. The
scripted `ctx start` command SHALL retain its feature creation contract.

#### Scenario: Operator creates a task from an empty workspace

- **GIVEN** a managed code repository has no active task
- **WHEN** the operator enters a Cyrillic title and an optional ticket key in New Task and submits
- **THEN** the TUI creates the linked worktree with a valid slug and OpenSpec scaffold, persists the task linkage, and opens its Spec & Tasks view
- **AND** a failed creation leaves the form values available for correction

#### Scenario: Operator switches worktree from a secondary screen

- **GIVEN** another managed worktree is available
- **WHEN** the operator opens Switch Worktree from Commands and selects it
- **THEN** its task opens and the TUI loads its local changes, Git state, and check plan

### Requirement: Embedded In-TUI Agent Chat Without External Terminal Switch

Chat SHALL run `agy`, `codex`, and `pigo` through the embedded streaming
workflow with existing hook preparation and fail-closed prompt screening.
The composer SHALL identify the task, worktree, and agent. A turn SHALL own a
task-scoped transcript, status, and cancellable lifetime. The TUI SHALL resume
the saved conversation when its task and agent ownership can be established.

#### Scenario: Operator switches tasks while an agent streams

- **GIVEN** an agent is streaming for task A and task B is also openable
- **WHEN** the operator visits B, then returns to A
- **THEN** A shows its own transcript, draft, status, and scroll position, and B has received no events from A
- **AND** completion refreshes the originating specification, checklist, and Git state without redirecting the operator

#### Scenario: Operator cancels a starting or streaming turn

- **GIVEN** an agent turn is starting or streaming
- **WHEN** the operator activates Stop in the originating task's chat
- **THEN** the TUI requests cancellation, cleans up any resulting child process, and retains received output
- **AND** another turn for the task can start after cleanup

#### Scenario: Operator resumes the conversation for the matching task and agent

- **GIVEN** a saved conversation belongs to the selected task and agent
- **WHEN** the operator sends a new prompt after reopening the task
- **THEN** the TUI resumes the saved conversation
- **AND** selecting another task or agent cannot reuse that conversation

### Requirement: One-Key Default Agent Launch and Non-Secret Local UX Preferences

Open Chat SHALL use the configured default agent. Commands SHALL offer
changing the default agent and explicitly opening an external agent terminal.
The TUI SHALL persist non-secret preferences in the existing configuration
file. External launch SHALL use the configured agent with hooks and
`tea.ExecProcess` for terminal handoff.

#### Scenario: Operator picks a default agent

- **GIVEN** a temporary preferences file and a bearer token in memory
- **WHEN** the operator sets `pigo` as default and submits a prompt in Chat
- **THEN** the turn runs with `pigo` in the active worktree and the preferences file contains the selected agent without the token

### Requirement: Guided Transition from Analytics/Architecture Task to Code Implementation

For analytics and architecture tasks, Start Implementation SHALL identify the
eligible code target before dispatch, validate the source change, and use the
existing linked-task transition, including task context materialization.

#### Scenario: Operator transitions a linked task to code

- **GIVEN** an architecture or analytics task has a valid OpenSpec change and linked task metadata
- **WHEN** the operator selects a code repository and confirms Start Implementation
- **THEN** the resulting code worktree opens in Chat with the original task linkage, materialized context, and implementation phase
- **AND** a failed transition reports the issue against the source task

### Requirement: Unified Team and System Workspaces with Ergonomic CLI Entrypoints

Commands SHALL expose Proposals, Remote Specs, and Context Search in Team and
Worktrees, Checks, Admissions, Live Events, Audit, and Sources in System.
It SHALL expose existing advanced operations for repository management,
local OpenSpec scaffold, validation and archive, context sync, phase
changes, Git commit and merge preview, worktree preparation and removal,
remote spec pinning, and source synchronization. The TUI SHALL scope
mutations to the target displayed at activation. Commit, archive, worktree
removal, remote governance decisions, and confirmed-zone republish SHALL
identify their target in a confirmation form.

#### Scenario: Admin confirms a governance decision on the reviewed version

- **GIVEN** an admin has selected a pending proposal or an approvable remote spec
- **WHEN** the admin confirms the displayed decision
- **THEN** the request carries the exact displayed SHA-256 and, for specs, revision
- **AND** on conflict the TUI reloads the record and requires a fresh confirmation
- **AND** a non-admin cannot submit that decision

#### Scenario: Operator sees the exact target before a local mutation

- **GIVEN** the operator opens a commit, archive, or worktree removal form
- **WHEN** the operator reviews the form and confirms once
- **THEN** the form identifies the branch and files, change, or worktree path as appropriate
- **AND** the action runs once against that target and refreshes the affected state
- **AND** on a recoverable failure the error and editable inputs remain visible

## ADDED Requirements
### Requirement: Task and team workspace
Operators SHALL navigate between a task and the team knowledge base, share pinned versions across checkouts and review proposals by exact digest.
#### Scenario: Browse knowledge
- **WHEN** an operator opens Team and selects a search hit
- **THEN** the workspace displays the selected edition or reports a version conflict
#### Scenario: Share a pinned version
- **WHEN** a colleague opens the same task after its source changes
- **THEN** the previously pinned version remains accessible
#### Scenario: Publish a decision
- **WHEN** a reviewer approves the exact proposal revision
- **THEN** a recoverable publication makes the decision discoverable in the team knowledge base

## ADDED Requirements
### Requirement: Independent reading windows
Operators SHALL open read-only snapshots and keep reading windows when returning to the workspace.
#### Scenario: Compare two sources
- **WHEN** an operator opens two sources and enables comparison on a wide terminal
- **THEN** both are visible, and narrowing the terminal shows the focused window
#### Scenario: Return to work
- **WHEN** an operator searches a window and returns to the workspace
- **THEN** the draft remains intact and reopening the reader retains its search
