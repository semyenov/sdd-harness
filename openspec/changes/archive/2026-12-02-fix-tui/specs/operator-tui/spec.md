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
