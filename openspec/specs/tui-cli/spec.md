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

## MODIFIED Requirements

### Requirement: Local and Worktree OpenSpec Discovery
The Go TUI SHALL discover local active changes and baseline specs in the repository and linked worktrees, display documents and validation state in the owning worktree, and support switching available change files and a discoverable local-client handoff for that worktree. Synced specs remain available through Remote Specs.

#### Scenario: Uncommitted worktree specification is discoverable
- **GIVEN** an active change exists only in a linked worktree
- **WHEN** the operator refreshes and opens its documents
- **THEN** the TUI displays its validation status and available files, and offers a local-client handoff targeting that same worktree

### Requirement: Seamless Interactive Agent Chat Handoff
The Go TUI SHALL offer a choice of available supported local interactive clients for the selected task worktree instead of embedded chat. It SHALL prepare existing hooks and harness services, pass relevant task and change context, suspend terminal ownership for the client and restore it on exit, and refresh the originating worktree. OpenTUI and its chat remain unchanged.

#### Scenario: Choose and exit a local interactive client
- **GIVEN** an operator selects a worktree and an available supported client
- **WHEN** the operator launches the client and it exits
- **THEN** the TUI prepares hooks, launches it in that worktree with task and change context, restores terminal control, and refreshes the originating worktree

## ADDED Requirements

### Requirement: Preserve Local Discovery and Agent Handoff
The improved Go TUI SHALL preserve local and worktree OpenSpec discovery and switching between available change files. It SHALL remove embedded chat from the Go TUI only and instead let the operator choose an available supported local interactive client. It SHALL launch that client in the selected task worktree with relevant task and change context and existing SDD hooks preserved. It SHALL restore terminal control and refresh the originating worktree after normal or unsuccessful client exit, without attributing the result to another task. OpenTUI and its chat SHALL remain unchanged.

#### Scenario: Launch and return to selected worktree
- **GIVEN** an operator selects a locally discovered OpenSpec change in a linked worktree
- **WHEN** the operator launches a supported interactive agent and the agent exits
- **THEN** the chosen client receives the task and change context in that worktree with existing SDD hooks preserved, terminal control returns to the TUI, the originating worktree is refreshed, and the operator can still inspect the change files

#### Scenario: Local client is unavailable or fails to launch
- **GIVEN** an operator selects a task and a supported local client is missing or fails to start
- **WHEN** the handoff is attempted
- **THEN** the TUI restores terminal control and the selected task context, reports an actionable error, and allows selection of another available client

#### Scenario: Client exits unsuccessfully
- **GIVEN** a local client was launched for worktree A
- **WHEN** it exits unsuccessfully after the selected task changes
- **THEN** the TUI restores terminal control, reports the failure and refreshes A without attributing its result to another worktree

#### Scenario: Migrate embedded chat workflows
- **GIVEN** the Go TUI has embedded chat workflows or persisted conversation data
- **WHEN** the migration is reviewed before production implementation
- **THEN** entry points and SDD hooks are mapped to local-client handoff, data disposition and operator access are documented without silent deletion, and unresolved incompatibilities block implementation

#### Scenario: Scope and approval before implementation
- **GIVEN** this change proposes removing embedded chat from the Go TUI
- **WHEN** production implementation is considered
- **THEN** the existing approval is recorded, unresolved coordination and migration gates still apply, and OpenTUI and its chat remain unchanged

### Requirement: Safe Local Client Handoff Boundaries
The Go TUI SHALL snapshot the selected task identity, absolute worktree and exact change slug at activation. Before launching, it SHALL verify that the task and change belong to that worktree and that the existing session explicitly binds the same task and exact change slug; an inferred branch/worktree or most-recent-change discovery fallback is insufficient authorization. If the explicit binding is missing, mismatched, or ambiguous, it SHALL block with a corrective action rather than fall back to another change. It SHALL use the existing session and materialized context and SHALL NOT place prompts or secrets in arguments, logs, or new handoff files. It SHALL preserve the existing harness and MCP preparation, phase gates, stop/check/admission controls, and worktree concurrency guards.

A client is available for handoff only when its executable is present and its installed integration has been verified to invoke all callbacks required by the active harness and context-delivery policies. In particular, `pigo`/`pi-go` SHALL NOT be offered when SessionStart or BeforeTurn delivery is required unless an independently verified equivalent is supported; generated configuration alone is insufficient. If no client qualifies, explain the missing prerequisites and leave local work usable. The change SHALL NOT modify OpenTUI, its conversation store, or shared streaming APIs.

#### Scenario: Ambiguous change blocks handoff
- **GIVEN** multiple changes share a worktree and its session does not resolve to the selected change
- **WHEN** the operator launches a client
- **THEN** no client is launched and the TUI explains how to select or reconcile the correct session and change

#### Scenario: Missing required callback blocks client
- **GIVEN** an installed client has not demonstrated a callback required by active harness policy
- **WHEN** the operator opens client selection
- **THEN** that client is unavailable with an actionable explanation, even if its configuration file was generated

### Requirement: Preserve Go TUI Conversation References
A separately delivered migration release SHALL retain embedded chat and offer a local operator-controlled export of current in-memory draft and transcript to a user-selected private file, warn that it may contain secrets, and never export automatically. The removal release SHALL NOT ship until the migration release has been made available to operators, its export and guidance verified, and operators have had a communicated opportunity to use it while their existing session is still running; a single release that adds export and removes chat does not satisfy this requirement. In-memory content lost before the migration release cannot be recovered. The Go TUI SHALL preserve existing `.context/session.json` conversation IDs and owners, including ownerless references, without overwriting or deleting them as a migration. It SHALL document local access to that private file and session reference, including its sensitivity and that a reference is not a transcript. It SHALL NOT automatically resume any old reference; client-specific manual resume MAY be documented only after verifying ownership and actual client support. Where no verified resume exists, explicitly state that history recovery is not guaranteed. Already lost in-memory content SHALL NOT be represented as recoverable.

#### Scenario: Export and retain existing references
- **GIVEN** an operator has an in-memory transcript and an existing task-owned or ownerless session reference
- **WHEN** the operator opts to export before removal
- **THEN** the TUI warns about secrets, writes only to the selected private local file, and leaves the existing reference unchanged
- **AND** no automatic resume or history conversion is claimed

#### Scenario: Export is available before chat removal
- **GIVEN** operators are using a Go TUI version with embedded chat
- **WHEN** the migration release is delivered
- **THEN** embedded chat remains available with a documented export action and operators receive notice and an opportunity to export before a later removal release
- **AND** the removal release is blocked until that delivery, verification and communication have occurred

#### Scenario: Discovery fallback cannot authorize handoff
- **GIVEN** discovery infers a change from the branch or most recently modified change but the session lacks an explicit matching task and change binding
- **WHEN** the operator attempts client handoff
- **THEN** the launch is blocked with an actionable binding correction rather than treating discovery inference as authorization

#### Scenario: No verified history access
- **GIVEN** a preserved reference has no verified client-specific resume path or has no owner
- **WHEN** the operator inspects migration guidance
- **THEN** the guidance identifies the limitation without exposing the reference in logs or automatically attaching it to a task or client
