# Proposal: Simplified Guided UX for Operator TUI and `ctx` CLI

## Why

After shipping the initial 6-tab Operator TUI (`ctx-operator-tui`) and raw `ctx` CLI subcommands, everyday SDD usage still suffers from unnecessary friction and cognitive overhead:

1. **Admin console overload for daily development:** Six top-level tabs (`Workbench`, `Specs`, `Proposals`, `Verify`, `Search`, `Worktrees`), nested sub-views, 36 keybindings with cross-tab key conflicts (`m`, `z`, `A`, `R`), truncated footer hints, and noisy infrastructure status pills (`CP OK PG OK OV OK | SSE live #N`) force developers to remember dozens of shortcuts for routine feature work.
2. **Multi-step ceremony to start and advance a feature:** Starting a new task currently requires two separate multi-field wizards totaling nine inputs (`Prepare Worktree` + `Scaffold OpenSpec`), launching an agent repeatedly prompts to pick `agy`/`codex`/`pigo`, and the Workbench pipeline bar is passive -- it does not tell the developer what single action moves the task forward.
3. **Broken terminal ergonomics and subtle defaults bugs:** `tea.MouseModeCellMotion` is enabled without mouse handlers (breaking native terminal text selection and copy-paste), `activeLocalChange()` falls back alphabetically to the first change instead of matching the current branch/worktree, and default `CONTROL_PLANE_URL` differs between `cmd/ctx` (`8080`) and `Makefile` (`8799`).

## What Changes

Streamline both `ctx tui` and `cmd/ctx` around a **guided "one task, one next step" workflow** while preserving full power-user/admin governance and backward compatibility for all existing scripted `ctx` commands:

1. **Three-Workspace TUI Architecture (`internal/tui`):**
   - Consolidate the 6 tabs into 3 focused workspaces:
     - **`[1] Work`**: Guided SDD workspace with an interactive **Next Step** action bar (executable with `Enter`), a unified `Tasks / Files / Spec` view, and quick worktree switching via a lightweight `w` popover.
     - **`[2] Team`**: Unified team context hub combining Context Search (`/`), Pending Review Queue (Proposals + Remote Specs with a pending count badge), and SHA-256 governance actions.
     - **`[3] System`**: Operational and admin tooling (`Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, `Sources`), keeping daily work clutter-free while retaining every operator capability.
   - Simplify header chrome to show only `sdd-harness | <worktree> [<phase>] | online` when healthy, surfacing `offline`, `PG err`, `OV degraded`, or `DRIFT` badges only when action is required.
   - Replace the 36 conflicting keybindings with a compact, conflict-free core keymap (`1-3`, `j/k`, `Tab`, `Enter`, `a`, `n`, `w`, `Ctrl+K`, `r`, `?`, `q`) so the footer never truncates, while routing secondary and admin actions through the `Ctrl+K` Command Palette.
   - Disable terminal mouse capture (`tea.MouseModeNone`) so native terminal text selection and copy-paste work reliably.
   - Fix `activeLocalChange()` to match `session.SpecSlug`, then the active branch/worktree slug (e.g., `feat/next` or `feat-next` -> `next`), before falling back to the most recently modified active change.

2. **One-Step Flows and Guided Next-Step Engine (`internal/ctxclient`):**
   - Introduce `ctxclient.ComputeNextStep(...)` shared between `ctx tui` and `ctx next` to determine the single recommended next lifecycle action (sync drift, start/write spec, fix validation issues, advance `spec -> implement`, continue with agent, run checks, commit, or archive).
   - Introduce `ctxclient.StartFeature(...)` to create a linked `feat/<slug>` worktree in `phase=spec`, initialize `.context/` bound to `<slug>`, and scaffold a valid `openspec/changes/<slug>/` skeleton in a single step requiring only a feature name/slug (with optional short why summary).
   - Add one-key default agent launch (`a` in `[1] Work`) backed by a non-secret local user preferences file (`~/.config/sdd-harness/config.json`, overridable via `SDD_CONFIG_PATH`) storing `default_agent`, `control_plane_url`, and `worktree_parent_dir`.

3. **Ergonomic `ctx` CLI Entrypoints (`cmd/ctx`):**
   - Invoking `ctx` with no arguments in an interactive TTY launches `ctx tui` directly (printing concise help in non-TTY).
   - Add `ctx start <slug>` (one-command feature start), `ctx next` (human-readable status + next step, with `--run` and `--json`), and `ctx go` (short alias for `ctx chat`).
   - Align the default `CONTROL_PLANE_URL` fallback to `http://127.0.0.1:8799` across `cmd/ctx` and `Makefile`, while keeping `CONTROL_PLANE_URL` env/flag and all existing subcommands fully backward-compatible.

## Non-Goals

- No changes to `control-plane` HTTP API contracts, PostgreSQL schema, or OpenViking governance boundaries.
- No removal of any existing admin/operator capability (`Worktrees`, `Checks`, `Admissions`, `Live Events`, `Audit`, `Sources`, SHA-256 approvals/rejections remain available in `[2] Team`, `[3] System`, and `Ctrl+K`).
- No storing bearer tokens, API keys, or secrets in the local UX preferences file.
- No web dashboard, embedded PTY multiplexer, or non-Go runtime dependencies.
- No changes to `cmd/harness-hook` stdlib-only isolation.
