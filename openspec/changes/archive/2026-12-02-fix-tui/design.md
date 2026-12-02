# Design: Task-Centric Operator TUI (`fix-tui`)

## Architecture

### 1. Screen Layout and Navigation Model (`internal/tui`)

The TUI uses a calm, predictable layout optimized for immediate situational awareness:

- **Top Navigation Bar:** Primary workspace switcher (`Tasks` [default], `Team`, `System`), active repository/branch indicator, online/offline status, and `+ New Task` trigger.
- **Tasks Workspace (Default View):**
  - **Left Column -- Task List:** Displays all discovered local tasks/worktrees plus configured `analytics` / `architecture` repository tasks. Each item shows:
    - Task title / slug and linked task badge (`task_key`, e.g. `RISKINT-168`)
    - Repo role tag (`analytics`, `arch`, `code`)
    - Stage pill (`TASK`, `SPEC`, `IMPL`, `VERIFY`, `DONE`)
    - Checklist progress (`done/total`) and live agent spinner when an embedded turn is running
  - **Right Column -- Active Task Stage & Workspace:**
    - **Stage Pipeline Bar:** `Task -> Spec -> Implement -> Verify -> Done` showing the active stage, linked task reference (`task_key` / repo path), and explicit primary transition button(s) (e.g. `Move to Implement`, `Create Code Worktree`, `Run Checks`, `Commit`, `Archive`).
    - **View Switcher (3 explicit tabs, clickable + single-key):**
      1. `Chat`: Embedded agent conversation viewport + multi-line/single-line prompt composer + streaming status + cancel (`Esc`/`Ctrl+X`) + agent selector (`agy`/`codex`/`pigo`).
      2. `Spec & Tasks`: Split or stacked view of the linked task/OpenSpec documents (`proposal.md`, `design.md`, `spec.md`, plus linked analytics/architecture task file) and interactive `tasks.md` checklist with `+ Add Task Item` and toggle (`Space`/`Enter`).
      3. `Files & Checks`: Changed files with native git diff, `.harness/checks.json` runner with live step badges/output, git commit, and merge-tree preview.
- **Mouse and Keyboard Discipline:**
  - Enable `tea.MouseModeCellMotion` so clicking tasks in the left rail, view tabs, stage transition buttons, and scrolling viewports work naturally.
  - Reserve `Enter` strictly for acting on the currently focused element (selecting a task, submitting a chat message, toggling/opening a focused item, or triggering a focused button) rather than firing an unexpected global action.
  - Eliminate `[` / `]` sub-view cycling and reduce case-sensitive shortcuts to a minimal, discoverable set shown explicitly in the contextual action bar.

### 2. Embedded In-TUI Agent Runner (`internal/ctxclient/chat_stream.go`, `internal/tui/chat_pane.go`)

Instead of suspending Bubble Tea with `tea.ExecProcess`, the TUI executes agent turns asynchronously inside the TUI event loop:

- **Unified Runner Contract (`ctxclient.AgentTurnOptions`, `ctxclient.AgentStreamEvent`):**
  - Reuses `WriteWorktreeHooks`, `WriteWorktreeMCP`, and `EnsureHarnessDaemon` so all SDD guardrails (`SessionStart`, `PreToolUse`, `PostToolUse`, `Stop`) and MCP servers remain active.
  - Builds agent-specific streaming commands with explicit argument slices (never shell interpolation):
    - `agy`: `agy --print --output-format stream-json [--conversation <id>] <prompt>`
    - `codex`: `codex exec --json [resume <id>] <prompt>`
    - `pigo`: `pi-go --print <prompt>` (or JSON/line-stream fallback)
  - Emits typed `AgentStreamEvent` messages (`EventSession`, `EventAssistantDelta`, `EventToolStart`, `EventToolEnd`, `EventError`, `EventDone`) over a Go channel bridged into Bubble Tea `tea.Msg`.
- **Per-Task Session Persistence:**
  - Persists `agent_conversation_id` (non-secret identifier) in `.context/session.json` so switching between tasks in the left rail preserves separate chat threads and resumes the exact conversation for each task.
  - Supports running/cancelling an active turn with `context.CancelFunc` while allowing the user to inspect `Spec & Tasks` or `Files & Checks` without interrupting the stream.
  - Automatically refreshes git status, `tasks.md`, OpenSpec validation, and `.context/` when a turn completes.
  - Keeps launching an external full-screen agent (`tea.ExecProcess`) only as an optional Command Palette command ("Open External Agent Terminal").

### 3. Managed Multi-Repository Registry & Task Linkage (`internal/ctxclient`, `internal/harness`)

- **Managed Repository Registry (`UserConfig` and `.harness/workspace.json`):**
  - Add non-secret `ManagedRepo` entries (`name`, `path`, `role`: `analytics` | `architecture` | `code`, `default_base_ref`) stored in `UserConfig.ManagedRepos` and/or `.harness/workspace.json`.
  - Automatically includes the current repository if not listed; supports managing an arbitrary set of repositories (e.g. `analytics`, `rint-docs` / `architecture`, `ri-adapter-bki-formats`, `sdd-harness`) with a dedicated `Repos` management modal in the TUI. No tokens or credentials are ever stored.
  - Each managed repository surfaces its active describing task(s), active worktrees, current stage, and git status in the TUI Left Rail (grouped or filterable by repository).
- **Session & Task Linkage Metadata (`harness.SessionBinding` in `.context/session.json`):**
  - Extend `SessionBinding` with optional backward-compatible fields:
    - `task_key` (e.g. `RISKINT-168` or local task slug)
    - `task_title`
    - `task_repo_name` (logical repo name from the managed registry)
    - `task_repo_role` (`analytics` | `architecture` | `code`)
    - `task_repo_path` (source repository path where the task lives)
    - `task_doc_path` (relative path to linked task document)
    - `task_uri` (optional `viking://` or external reference URI)
    - `target_repo_path` (optional linked target code repository path for implementation handoff)
    - `agent_conversation_id` (embedded chat session ID)
- **Cyrillic-Safe Slug Transliteration (`ctxclient.NormalizeSlug`):**
  - Transliterate Russian/Cyrillic letters to Latin ASCII before kebab-case cleanup so titles like `"Привязка к задаче"` become `"privyazka-k-zadache"` instead of failing with an empty slug error.
- **Task Creation & Transition to Implementation:**
  1. **Create Task in Any Managed Repository (`analytics`, `architecture`, or `code`):**
     - Modal collects: Source/Owner Repository (selected from the managed repository registry), optional Target Code Repository (when authoring in `analytics` or `architecture`), Task Key / Ticket ID (optional, e.g. `RISKINT-168`), Title (Latin or Cyrillic), Summary/Why, and optional link to an existing remote spec or control-plane search hit.
     - For `analytics` or `architecture` repos: creates a structured task/OpenSpec change inside that repository, binds `.context/session.json` with `phase=spec` and task linkage metadata (including target code repo if chosen), and opens it immediately in the TUI.
     - For `code` repos: creates linked `feat/<slug>` worktree + OpenSpec change + task linkage metadata in `.context/session.json` and `proposal.md`.
  2. **Seamless Transition to Development (`Task/Spec -> Implement`):**
     - When viewing a task created in `analytics` or `architecture`, the explicit **"Start Development / Implement"** transition:
       - Validates the task/OpenSpec artifacts (or warns with actionable issues).
       - Lets the developer confirm or pick the target `code` repository from the managed registry (pre-filled from `target_repo_path` if already linked).
       - Creates (or activates) a linked development worktree `feat/<slug>` in the chosen `code` repository.
       - Copies/references the linked task linkage metadata (`task_key`, `task_repo_name`, `task_repo_role`, `task_repo_path`, `task_doc_path`, `task_uri`) into the code worktree's `.context/session.json`, scaffolds or links the code OpenSpec change, materializes the linked analytics/architecture task document alongside the `control-plane` context pack into `.context/materials/`, and sets `phase=implement` (or `spec` if code-level OpenSpec still needs authoring, clearly indicated in the transition dialog).
     - When already in a code worktree in `phase=spec`, **"Move to Implement"** validates the active OpenSpec change, updates `.context/session.json` to `phase=implement`, re-materializes `.context/brief.md`, and keeps the user inside the TUI ready to prompt the embedded agent.
  3. **In-TUI Checklist Task Item Creation (`ctxclient.AddTaskItem`):**
     - Adds a `- [ ] <text>` entry to the active change's `tasks.md` directly from the `Spec & Tasks` view without leaving the TUI.

## Security and Compatibility

- All git worktree, status, diff, merge-tree, and commit operations continue using native `git` via `os/exec` with explicit argument slices.
- Embedded agent commands never use shell interpolation and never print or log raw `CONTROL_PLANE_TOKEN`, `OPENVIKING_API_KEY`, or secrets in chat transcripts or audit logs.
- Existing offline mode remains fully functional: local task creation, Cyrillic transliteration, analytics/architecture local repo linking, checklist editing, spec validation, embedded agent chat, checks, and git operations work when `control-plane` is unreachable.

## Verification Strategy

- Unit tests in `internal/ctxclient` for Cyrillic slug transliteration, `AddTaskItem`, `SessionBinding` task linkage persistence, analytics/architecture repo task creation, and transition to code worktree with materialized linked context.
- Unit tests in `internal/ctxclient` for streaming agent runner command construction and NDJSON event parsing (`agy`, `codex`, `pigo`) with mock executable scripts (zero network dependencies).
- Bubble Tea v2 headless model tests in `internal/tui` covering every OpenSpec scenario: left-rail task overview, stage pipeline rendering, mouse + keyboard navigation, embedded chat streaming without `tea.ExecProcess`, task creation/linkage across repos, checklist item addition, and `Spec -> Implement` transition.
- Full verification via `go test -race ./...` and `openspec.ValidateChange`.
