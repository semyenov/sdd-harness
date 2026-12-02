# Proposal: Task-Centric Operator TUI with Embedded Agent Chat and Multi-Repo Task Linkage

## Why

The current `ctx tui` is hard to understand and operate in daily engineering workflows:

1. **No immediate situational awareness:** Opening `ctx tui` drops the user into a single active worktree sub-view without showing all active tasks, where each task lives, what stage it is in, or what external/repository task it is linked to.
2. **Opaque navigation and conflicting controls:** 3 top-level tabs hide 12 sub-views behind `[` / `]`, ~30 case-sensitive shortcuts (`a`/`A`, `d`/`D`, `p`/`P`, `r`/`R`, `s`/`S`), no mouse interaction (`MouseModeNone`), and an overloaded `Enter` key that executes an implicit "Next Step" instead of acting on the selected row.
3. **Broken task creation and missing task linkage:** Pressing `n` on `Tasks` cannot add checklist items to `tasks.md`, instead scaffolds a full git worktree whose `NormalizeSlug` rejects Cyrillic titles, and provides no way to bind a task/ticket key (e.g. `RISKINT-168`) or create/link tasks in dedicated `analytics` and `architecture` repositories before moving to code implementation.
4. **Forced exit to an external chat:** Launching an agent suspends `ctx tui` via `tea.ExecProcess` and throws the user out into a separate CLI chat session, breaking visibility of tasks, specifications, pipeline stages, diffs, and checks.

## What Changes

Redesign `ctx tui` around a clear, task-centric developer workspace where the entire lifecycle happens inside the TUI:

1. **Task-Centric Home Screen and Explicit Stage Pipeline (`internal/tui`):**
   - Replace hidden sub-tab switching with a single clear developer home layout:
     - **Left Rail (Tasks):** Always-visible list of active tasks/worktrees showing task title, linked task/ticket badge (e.g. `RISKINT-168`), source repository role (`analytics`, `architecture`, `code`), stage badge (`TASK`, `SPEC`, `IMPL`, `VERIFY`, `DONE`), `tasks.md` progress, git dirty count, and live agent activity indicator.
     - **Top Stage Bar (Lifecycle Pipeline):** Explicit step bar `1. Task -> 2. Spec -> 3. Implement -> 4. Verify -> 5. Commit/Archive` highlighting the current stage and exposing clear, labeled stage-transition actions (e.g. `Start Implementation`, `Run Checks`, `Commit`, `Archive`) selectable by keyboard or mouse.
     - **Main Workspace Area:** Simple single-level workspace views (`Chat`, `Spec & Tasks`, `Files & Checks`) with predictable `Enter` behavior, full mouse click/scroll support, and no `[` / `]` sub-tab navigation.
   - Move team governance and system/admin views (`Team`, `System`) into secondary views so they do not clutter daily task execution.
2. **Embedded In-TUI Agent Chat (`internal/tui`, `internal/ctxclient`):**
   - Run agent turns (`agy`, `codex`, `pigo`) directly inside the TUI `Chat` view using non-interactive streaming execution (`agy --print --output-format stream-json`, `codex exec --json`, `pi-go` streaming) while preserving per-task conversation continuity, `harnessd` hooks, and MCP auto-wiring.
   - Stream assistant text, tool activity, and completion status live into the TUI without suspending the interface or launching an external chat window. Keep external interactive launch strictly as an opt-in Command Palette fallback.
3. **Task Linkage and Managed Multi-Repository Authoring (`internal/ctxclient`, `internal/harness`, `internal/tui`):**
   - Support a configurable registry of managed repositories (in `UserConfig` and/or `.harness/workspace.json`), each with a name, local path, and role (`analytics`, `architecture`, or `code`), so operators can manage a full portfolio of repositories (for example `analytics`, `rint-docs` / `architecture`, and multiple service `code` repositories) from one TUI.
   - Bind every managed repository workspace/worktree to the task that describes it (`task_key`, `task_title`, `task_repo_name`, `task_repo_role`, `task_repo_path`, `task_doc_path`, `task_uri`, `target_repos`) persisted in `.context/session.json` and `proposal.md`.
   - Allow creating a new task inside any configured `analytics`, `architecture`, or `code` repository -- or linking an existing task/ticket from those repositories or `control-plane` -- with Cyrillic-safe slug transliteration.
   - Support seamless transition from an `analytics` or `architecture` task to code implementation in any selected target `code` repository: creating/activating the linked code worktree, materializing the linked task document and `control-plane` context pack into `.context/materials/`, validating the spec, and switching phase to `implement` in one guided action.
   - Support adding and toggling checklist items in `tasks.md` directly inside the `Spec & Tasks` view.

## Non-Goals

- Replacing the underlying OpenSpec file layout, `harnessd` hook architecture, or `control-plane` HTTP/MCP APIs.
- Introducing non-Go runtimes or breaking existing scripted `ctx` CLI subcommands (`ctx status`, `ctx spec`, `ctx worktree`, `ctx next`).
- Storing bearer tokens or secrets in `UserConfig` or `.harness/workspace.json`.
