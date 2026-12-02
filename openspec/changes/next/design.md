# Design: Simplified Guided UX for Operator TUI and `ctx` CLI

## 1. Architecture and Package Boundaries

All UX logic is shared between `cmd/ctx` and `internal/tui` through `internal/ctxclient`, keeping `cmd/harness-hook` strictly Go standard library only and leaving `control-plane` / PostgreSQL / OpenViking contracts untouched:

```
cmd/ctx/main.go
  |-- default (no args, TTY) -> ctx tui
  |-- ctx start <slug>       -> ctxclient.StartFeature
  |-- ctx next [--run|--json]-> ctxclient.ComputeNextStep (+ optional executor)
  |-- ctx go                 -> alias for ctx chat (uses saved default_agent)
  |-- existing subcommands   -> status, sync, search, spec, proposal, worktree, chat, tui
  v
internal/ctxclient/
  |-- config.go              # Non-secret local UX preferences (~/.config/sdd-harness/config.json)
  |-- workflow.go            # StartFeature (1-step worktree + OpenSpec) & ComputeNextStep engine
  |-- worktree.go            # Existing git worktree + .context/ management (reused)
  |-- openspec_workflow.go   # Existing OpenSpec scaffold/tasks + branch-aware change resolver
  |-- chat.go                # Existing harnessd auto-start + hook config + exec.Cmd builder
  v
internal/tui/
  |-- app.go                 # 3-workspace router (Work, Team, System), quiet header, MouseModeNone
  |-- keymap.go              # Minimal conflict-free global keymap (~10 core bindings)
  |-- palette.go             # Ctrl+K Command Palette (secondary + admin actions, default agent switch)
  |-- modals.go              # Simplified 1-step New Feature wizard, Quick Worktree Switcher (w), etc.
  |-- tab_work.go            # [1] Work: Next Step Action Bar, Tasks / Files / Spec sub-views
  |-- tab_team.go            # [2] Team: Search + Pending Review Queue (Proposals & Remote Specs)
  |-- tab_system.go          # [3] System: Worktrees, Checks, Admissions, Live Events, Audit, Sources
```

Strict isolation guarantees:
- `cmd/harness-hook`, `internal/hookwire`, and `internal/adapters/*` NEVER import `internal/ctxclient`, `internal/tui`, or `charm.land/*`.
- All Git operations continue using native `git` via `os/exec.Command("git", ...)` with explicit argument slices.
- OpenViking remains strictly behind `control-plane` HTTP/MCP boundaries; `ctx` never writes to `viking://resources/` directly.

## 2. Shared Guided Workflow Engine (`internal/ctxclient/workflow.go`)

### 2.1 Branch-Aware Active Change Resolution

`ResolveActiveChange(worktreePath, branch string, session *harness.SessionBinding, changes []OpenSpecChangeInfo) *OpenSpecChangeInfo` resolves the active OpenSpec change in strict priority order:
1. Exact match against `session.SpecSlug` (when non-empty).
2. Match against normalized branch/worktree slug: strip common prefixes (`feat/`, `fix/`, `chore/`, `feat-`, `fix-`, `chore-`) from `branch` and `filepath.Base(worktreePath)` and match against `change.Name`.
3. Most recently modified change directory (`os.Stat` mtime) as deterministic fallback when multiple active changes exist and none matches the branch/session.

### 2.2 Next-Step Computation (`ComputeNextStep`)

`NextStep` represents the single highest-priority lifecycle action for the active worktree:

```go
type NextStepID string

const (
    NextStepSyncDrift      NextStepID = "sync_drift"
    NextStepStartFeature   NextStepID = "start_feature"
    NextStepWriteSpec      NextStepID = "write_spec"
    NextStepFixSpec        NextStepID = "fix_spec"
    NextStepAdvanceImpl    NextStepID = "advance_implement"
    NextStepLaunchAgent    NextStepID = "launch_agent"
    NextStepRunChecks      NextStepID = "run_checks"
    NextStepCommitChanges  NextStepID = "commit_changes"
    NextStepArchiveChange  NextStepID = "archive_change"
)

type NextStep struct {
    ID          NextStepID `json:"id"`
    Title       string     `json:"title"`       // Short action label, e.g. "Approve & start implementing"
    Reason      string     `json:"reason"`      // Concise explanation of why this is next
    Phase       string     `json:"phase"`
    ChangeName  string     `json:"change_name,omitempty"`
    CLICommand  string     `json:"cli_command"` // Equivalent command for non-interactive users
}
```

Deterministic evaluation rules (evaluated top-to-bottom):
1. **Spec drifted (`session.SpecDrifted == true`):** `sync_drift` ("Sync spec drift into .context").
2. **No active OpenSpec change:** `start_feature` ("Start a new feature (worktree + OpenSpec)").
3. **Active change has validation issues (`len(change.Issues) > 0`):** `fix_spec` ("Fix N OpenSpec validation issue(s)").
4. **Active change is still unmodified scaffold placeholder (e.g., `proposal.md` matches untouched template) in `phase=spec`:** `write_spec` ("Open agent to write specification").
5. **Spec valid and `phase == spec`:** `advance_implement` ("Validate spec & switch to implement").
6. **`phase == implement` and (`TotalTasks > 0 && DoneTasks < TotalTasks` or (`len(gitFiles) == 0 && !checksPassed`)):** `launch_agent` ("Continue implementation with agent").
7. **Tasks complete (or changes exist) and latest checks have not passed:** `run_checks` ("Run .harness/checks.json verification").
8. **Checks passed and `len(gitFiles) > 0`:** `commit_changes` ("Commit verified changes").
9. **Checks passed and git tree clean:** `archive_change` ("Archive completed OpenSpec change").

### 2.3 One-Step Feature Start (`StartFeature`)

`StartFeature(ctx, client, StartFeatureOptions)` executes atomically (best-effort rollback info on failure):
1. Normalizes `Name` into a kebab-case `slug` (e.g., `"Simplify UX"` -> `simplify-ux`, rejecting empty or path-traversal inputs).
2. Defaults `Branch = "feat/" + slug`, `BaseRef = "HEAD"`, `ParentDir = filepath.Join(repoRoot, ".worktrees")`, `Phase = contracts.PhaseSpec`.
3. Calls `PrepareWorktree` to create `<ParentDir>/feat-<slug>` with `.context/{session.json,brief.md}` and `SpecSlug = slug`.
4. Calls `ScaffoldOpenSpecChange` inside the new worktree creating `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<slug>/spec.md}` that passes `openspec.ValidateChange`.
5. Returns `{WorktreeDir, Branch, ChangeDir, Slug}` so both `ctx start` and the TUI immediately activate the new worktree and focus `[1] Work`.

## 3. Local Non-Secret UX Preferences (`internal/ctxclient/config.go`)

Preferences are stored as JSON at `$XDG_CONFIG_HOME/sdd-harness/config.json` (defaulting to `~/.config/sdd-harness/config.json`, or overridden by `SDD_CONFIG_PATH` for tests):

```json
{
  "default_agent": "agy",
  "control_plane_url": "http://127.0.0.1:8799",
  "worktree_parent_dir": ""
}
```

Security and precedence rules:
- **Never stores secrets:** `Token` / `CONTROL_PLANE_TOKEN` is intentionally omitted from the struct and never written to disk.
- **Precedence:** Explicit CLI flag > environment variable (`CONTROL_PLANE_URL`, `SDD_DEFAULT_AGENT`) > saved config file > built-in default (`http://127.0.0.1:8799`, `agy`).
- **Failure behavior:** Missing config file returns built-in defaults without error; unreadable/corrupt config falls back safely to defaults with a non-fatal warning.

## 4. Streamlined 3-Workspace TUI Design (`internal/tui`)

### 4.1 Visual System (Crush / OpenCode / gh-dash Ergonomics)

To eliminate boxed-in visual clutter and achieve modern terminal craft on Lip Gloss v2:
- **Single-line unified top bar:** Combines the 3 workspace tabs on the left (`[1] Work  [2] Team (2)  [3] System`) with compact active worktree/phase and health state on the right (`feat-next [spec] | online`), separated from the workspace by a single subtle horizontal rule. This replaces the previous 3-row chrome stack (`HeaderBar` + `TabBar` + `PipelineBar`).
- **Border discipline (negative space over nested boxes):** Remove double full-box borders around the master list and detail viewport. Use generous inner padding (`Padding(0, 1)` / `Padding(1, 2)`), a single subtle vertical divider between panes (or subtle horizontal divider when stacked below 108 cols), and a clean left-border accent rail on the active pane / selected row / Next Step callout. Reserve full rounded borders (`lipgloss.RoundedBorder()`) exclusively for floating overlays (`Ctrl+K` Command Palette, `w` Worktree Switcher, Huh v2 modals, and `?` Help).
- **4-tier adaptive color hierarchy (`theme.go`):**
  1. Canvas / elevated surface (calm dark charcoal `#0E1116` / `#161B22` or light equivalent via `tea.BackgroundColorMsg`).
  2. Subtle structural dividers (`#2A2E37` dark / `#D1D5DB` light).
  3. Text hierarchy: high-contrast primary foreground + muted secondary metadata.
  4. Single focus accent (used for active workspace tab, active left-rail indicator, and primary `Next` callout), reserving green/amber/red strictly for semantic statuses (`PASS`, `FAIL`, `DRIFT`, `offline`, `OV degraded`).
- **Command Palette (`Ctrl+K`) right-aligned shortcuts:** Each action row renders `Title` on the left, concise description in muted text, and its single-key shortcut right-aligned on the right (Zed/Crush style).

```
+------------------------------------------------------------------------------+
| [1] Work   [2] Team (2)   [3] System            feat-next [spec] | online    |
|------------------------------------------------------------------------------|
| | Next: [Enter] Validate spec & start implementing      (Spec ready, 0 err)  |
|                                                                              |
|  Tasks  Files  Spec              |  # Design: Simplified Guided UX           |
|                                  |                                           |
| | [ ] 1.1 Local preferences      |  All UX logic is shared between cmd/ctx   |
|   [ ] 1.2 Next-step engine       |  and internal/tui through ctxclient...    |
|   [ ] 2.1 3-workspace TUI        |                                           |
|                                                                              |
|------------------------------------------------------------------------------|
| Enter next | a agent (agy) | w switch | n new | Ctrl+K more | ? help | q quit|
+------------------------------------------------------------------------------+
```

Header rules:
- Healthy state: single top bar with `[1] Work  [2] Team  [3] System` on the left and `<branch-or-wt> [<phase>] | online` on the right.
- Alert state (appended only when non-OK): `offline`, `PG err`, `OV degraded`, or `DRIFT (d sync)`.
- Pending governance count badge `(N)` appears on `[2] Team` whenever `pendingProposals > 0`.
- `tea.View.MouseMode` is set to `tea.MouseModeNone` so native terminal text selection and copy-paste work without interception.

### 4.2 Workspaces

1. **`[1] Work`:**
   - Displays the interactive **Next Step Action Bar** driven by `ctxclient.ComputeNextStep`. Pressing `Enter` when focused on the action bar (or pressing `Enter` on an empty list / pressing `g`/`Enter` contextual trigger) executes the recommended step directly.
   - Left pane switches cleanly between 3 local work views via `[` / `]`:
     - **Tasks**: `tasks.md` progress bar + `Space` checkbox toggle.
     - **Files**: `git status` changed files + colored diff preview (`c` or `Ctrl+K` commit).
     - **Spec**: active OpenSpec change documents (`proposal.md`, `design.md`, `tasks.md`, `spec.md`) with validation badge (`v` validate, `x` archive via `Ctrl+K`).
   - Quick Worktree Switcher (`w`): floating Lip Gloss v2 overlay listing worktrees with branch, phase, dirty count, and drift marker; `Enter` switches active worktree immediately without leaving `[1] Work`.
   - One-key agent launch (`a`): immediately runs `BuildAgentCommand` with the saved `default_agent` via `tea.ExecProcess` without opening a redundant selection modal. Changing the default agent is exposed via `Ctrl+K -> Change Default Agent` and persisted to local preferences.

2. **`[2] Team`:**
   - Unified view with 3 sub-views (`[` / `]`):
     - **Queue** (default when pending proposals exist): Proposals list with status filter (`f`), Glamour preview, Create Proposal (`n`), and admin SHA-256 Approve (`A`) / Reject (`X`).
     - **Search** (`/` focuses query immediately): `GET /api/v1/search` with zone cycle (`z`: `all`/`confirmed`/`team`) and Glamour snippet preview.
     - **Remote Specs**: `GET /api/v1/specs` with Glamour preview, admin SHA-256 Approve (`A`), and Pin to active worktree (`P`).

3. **`[3] System`:**
   - Operational and admin sub-views (`[` / `]`):
     - **Worktrees**: full table with `Enter` activate, `n` prepare/start, `p` phase switch, `a` launch agent, `D` safe remove.
     - **Checks**: `.harness/checks.json` runner (`t` run all, `Enter` run step, `R` record admission).
     - **Admissions**: `GET /api/v1/admissions`.
     - **Live Events**: SSE ring buffer with `Last-Event-ID` reconnect status.
     - **Audit**: `GET /api/v1/audit` redacted telemetry with decision filter (`f`).
     - **Sources**: `GET /api/v1/sources` with sync (`S`), sync all (`A`), and confirmed OpenViking republish (`R`).

### 4.3 Conflict-Free Core Keymap

Global keys (never overloaded across tabs):
- `1`, `2`, `3`: switch workspace (`Work`, `Team`, `System`).
- `j`/`k` or `Up`/`Down`: move cursor or scroll detail pane.
- `Tab`: switch focus between master list and detail viewport.
- `[` / `]`: cycle sub-views within the current workspace.
- `a`: launch default agent in active worktree (immediate `tea.ExecProcess`).
- `w`: open Quick Worktree Switcher overlay.
- `n`: open contextual 1-step creation modal (`New Feature` on Work/System, `New Proposal` on Team).
- `d`: sync spec drift into `.context/` (when drifted or anytime on Work).
- `Ctrl+K`: Command Palette with all lifecycle, git, spec, governance, and preference actions (including `Change Default Agent`, `Switch Worktree Phase`, `Run Checks`, `Git Commit`, `Merge Conflict Preview`, `Validate OpenSpec`, `Archive OpenSpec Change`, `Sync Sources`).
- `r`: refresh workspace and retry `control-plane` connection.
- `?`: compact help overlay.
- `Esc`: close modal/palette/toast or return focus to master list.
- `q` / `Ctrl+C`: quit.

## 5. Ergonomic `cmd/ctx` CLI Enhancements

- **No-arg default:** When `ctx` is executed with no subcommand and stdout/stdin are a TTY, it invokes `TuiCmd.Run` directly. In non-TTY contexts (pipes, CI), it prints concise usage help and exits cleanly.
- **`ctx start <slug>`:** Accepts positional `<slug>`, optional `--why`, `--base-ref`, `--dir`, `--agent`, and `--open` (launches agent immediately after setup). Prints a concise 3-line summary (`Worktree`, `OpenSpec`, `Next`).
- **`ctx next`:** Accepts `--dir` (default `.`), `--run` (executes the recommended step when automatable, such as `advance_implement`, `run_checks`, `sync_drift`, or `launch_agent`), and `--json` (machine-readable `NextStep` payload).
- **`ctx go`:** Alias for `ctx chat` honoring saved `default_agent`.
- **Unified default URL:** Default `CONTROL_PLANE_URL` in `cmd/ctx` changes from `http://127.0.0.1:8080` to `http://127.0.0.1:8799` (matching `Makefile` and local docker-compose port), overridable via saved config, `CONTROL_PLANE_URL`, or `--url`.

## 6. Verification Strategy

- **Unit tests (`internal/ctxclient/`):**
  - `config_test.go`: save/load local preferences via `SDD_CONFIG_PATH`, verify precedence (flag > env > file > default), verify tokens are never persisted, verify graceful fallback on missing/corrupt files.
  - `workflow_test.go`: test `ResolveActiveChange` (spec slug match, `feat/<slug>` branch match, `feat-<slug>` dir match, mtime fallback), test every branch of `ComputeNextStep` (`sync_drift` through `archive_change`), and test `StartFeature` end-to-end against a real temporary git repo (creating linked worktree + valid OpenSpec passing `openspec.ValidateChange`).
- **TUI tests (`internal/tui/tui_test.go`):**
  - Verify 3-workspace navigation (`1`-`3`), quiet header when healthy vs alert badges when degraded/drifted, `tea.MouseModeNone` on rendered `tea.View`, and non-truncated concise footer at 80 and 120 cols.
  - Verify `[1] Work` Next Step bar computation and `Enter` execution, branch-aware active change resolution, `w` Quick Worktree Switcher overlay, `a` one-key default agent launch without picker modal, and `Ctrl+K` `Change Default Agent` persistence.
  - Verify `[2] Team` unified Search / Proposals / Remote Specs flows including RBAC and SHA-256 approve/reject modals.
  - Verify `[3] System` Worktrees / Checks / Admissions / Live Events / Audit / Sources flows and offline degraded mode.
- **CLI tests (`cmd/ctx/main_test.go`):**
  - Verify `ctx start`, `ctx next --json`, `ctx go` routing, non-TTY no-arg help behavior, unified `8799` default URL, and backward compatibility of legacy subcommands.
- **Architecture guard:** `go test -race ./...` including `cmd/harness-hook/stdlib_guard_test.go` and `make spec-validate`.
