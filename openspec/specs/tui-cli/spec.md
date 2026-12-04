# Capability: tui-cli

## Requirements

### Requirement: Multi-Tab Bubble Tea Terminal Interface
The `ctx tui` command SHALL launch a Bubble Tea (`github.com/charmbracelet/bubbletea`) terminal interface connecting to `control-plane` and presenting four keyboard-navigable views: `Specs`, `Proposals`, `Search`, and `Live`.

#### Scenario: User switches tabs and inspects specs and proposals
- **GIVEN** `ctx tui` is running against a healthy `control-plane`
- **WHEN** the user presses keys `1`, `2`, `3`, and `4` (or `Tab`)
- **THEN** the TUI switches active view without blocking the UI loop and renders list and detail panes adapted to the current terminal size

### Requirement: Local and Worktree OpenSpec Discovery
The `Specs` tab SHALL discover and display local OpenSpec active changes (`openspec/changes/<name>/`) and baseline specs (`openspec/specs/<cap>/spec.md`) across both the repository root and all active worktrees under `.worktrees/*`, alongside specs synced from `control-plane`, allowing file switching (`h`/`l`) and direct chat launch in the spec's worktree.

#### Scenario: Uncommitted spec written inside a worktree appears in Specs tab
- **GIVEN** an agent authored `openspec/changes/ctx-operator-tui/{proposal.md,tasks.md,specs/operator-tui/spec.md}` inside `.worktrees/feat-next-change`
- **WHEN** `ctx tui` loads or refreshes snapshots
- **THEN** `[wt:feat-next-change] ctx-operator-tui` appears at the top of the `Specs` tab with its OpenSpec validation status, file switcher tabs (`proposal.md`, `tasks.md`, `specs/operator-tui/spec.md`), and `c`/`Enter` launches chat inside `.worktrees/feat-next-change`

### Requirement: Interactive SHA-256 Approval and Proposal Authoring
The TUI SHALL allow an `admin` to approve a selected spec or pending proposal by its exact loaded SHA-256 (and revision for specs), and SHALL allow a `member` or `admin` to submit a new proposal inline.

#### Scenario: Admin approves a pending proposal from the Proposals tab
- **GIVEN** a pending proposal is selected on the `Proposals` tab
- **WHEN** the admin presses `a`
- **THEN** the TUI calls `POST /api/v1/proposals/{id}/approve` with the proposal's exact `blob_sha256`, refreshes the list, and displays a confirmation status message

#### Scenario: Member submits a new proposal inline
- **GIVEN** the user opens the proposal modal with `n` on the `Proposals` tab
- **WHEN** the user enters a title and body and submits
- **THEN** the TUI calls `POST /api/v1/proposals` and refreshes the pending list

### Requirement: Live Search and Real-Time SSE Event Stream
The TUI SHALL execute queries against `GET /api/v1/search` from the `Search` tab and maintain a background SSE subscription to `GET /api/v1/events` updating the `Live` tab and triggering state refresh on `spec.updated` or `context.updated`.

#### Scenario: Incoming SSE event updates Live feed automatically
- **GIVEN** `ctx tui` has an active SSE subscription to `control-plane`
- **WHEN** `control-plane` emits a `spec.updated` or `context.updated` event
- **THEN** the event appears at the top of the `Live` feed and the TUI triggers a background refresh

### Requirement: Seamless Interactive Agent Chat Handoff
Pressing `c` on a worktree or spec SHALL suspend the Bubble Tea TUI via `tea.ExecProcess`, auto-start `harnessd` if needed, wire git-excluded hooks for the active agent (`agy`, `codex`, or `pigo`), launch the interactive agent CLI, and cleanly resume the TUI when the agent exits.

#### Scenario: Switching target agent and launching chat prepares ExecProcess
- **GIVEN** the TUI has a discovered worktree selected on the `Live` tab
- **WHEN** the user cycles the agent selector with `g` and presses `c`
- **THEN** the TUI builds an interactive launch command for the chosen agent bound to that worktree and hands TTY control over via `tea.ExecProcess`

# Capability: tui-cli

## MODIFIED Requirements

### Requirement: Multi-Tab Bubble Tea Terminal Interface

The `ctx tui` entry point SHALL launch the task workspace defined in
`operator-tui`. The workspace and its command palette SHALL provide access
to local work, remote governance, context search, and live events. `ctx`
without arguments SHALL open the TUI in an interactive terminal and print
concise usage when non-interactive.

#### Scenario: Operator opens live events from a task

- **GIVEN** `ctx` opened interactively on a selected task
- **WHEN** the operator selects Live Events from Commands and then returns
- **THEN** the live feed opens and back navigation returns to the original task view

### Requirement: Local and Worktree OpenSpec Discovery

The TUI SHALL discover local active changes and baseline specs across the
repository and its linked worktrees. It SHALL show local documents in
Spec & Tasks for their worktree and synced specs in Remote Specs.

#### Scenario: Uncommitted worktree specification is discoverable

- **GIVEN** an active change exists only in a linked worktree
- **WHEN** the operator refreshes and opens the task's Spec & Tasks view
- **THEN** its documents and validation state are displayed and Chat targets the same worktree

### Requirement: Interactive SHA-256 Approval and Proposal Authoring

Proposals SHALL allow members and admins to submit proposals and admins to
confirm approval or rejection by exact SHA-256. Remote Specs SHALL allow
admins to confirm approval by exact SHA-256 and revision.

#### Scenario: Operator submits and reviews a proposal

- **GIVEN** a member has a valid proposal draft
- **WHEN** the member submits it and an admin later confirms approval
- **THEN** the proposal appears in the queue and the approval request uses the exact hash reviewed by the admin

### Requirement: Live Search and Real-Time SSE Event Stream

The TUI SHALL run remote context queries from Context Search and keep a
background SSE subscription. Live Events SHALL show received events, and
relevant remote lists SHALL refresh on updates without moving task focus.

#### Scenario: Updated specification arrives while the operator is on a task

- **GIVEN** the TUI is subscribed and the operator is viewing a task
- **WHEN** a `spec.updated` or `context.updated` event arrives
- **THEN** the event is available in Live Events and relevant remote data refreshes without changing the active screen

### Requirement: Seamless Interactive Agent Chat Handoff

Chat SHALL open an embedded session for the selected worktree. The
Open External Agent Terminal command SHALL support explicit
`tea.ExecProcess` handoff for `agy`, `codex`, and `pigo`.

#### Scenario: Operator explicitly opens and exits an external agent

- **GIVEN** the operator has selected a worktree with a configured agent
- **WHEN** the operator chooses Open External Agent Terminal and later exits the agent
- **THEN** the TUI wires the hooks for that worktree, hands off terminal control, and resumes with refreshed state for that worktree
