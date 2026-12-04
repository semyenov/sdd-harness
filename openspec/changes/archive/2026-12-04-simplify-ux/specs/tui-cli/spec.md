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
