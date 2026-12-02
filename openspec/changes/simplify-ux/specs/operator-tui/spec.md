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
