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
