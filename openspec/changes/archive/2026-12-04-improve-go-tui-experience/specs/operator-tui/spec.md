## MODIFIED Requirements

### Requirement: Charm v2 Interactive TUI Workbench, Adaptive Styling, and Command Palette
The Go `ctx tui` SHALL provide an adaptive Charm v2 task workspace with readable Markdown, keyboard navigation, discoverable commands and mouse activation and scrolling. It SHALL provide a discoverable native-selection mode that disables application mouse reporting so ordinary terminal drag selection and copy work without a terminal-specific modifier; returning to mouse mode SHALL restore click and scroll support. Keyboard access to all actions SHALL remain available in both modes. Local workflows SHALL remain available offline, and non-interactive invocation SHALL exit with guidance to scripted commands.

#### Scenario: Switch between mouse interaction and native text selection
- **GIVEN** the Go TUI is open with mouse interaction enabled
- **WHEN** the operator enables native-selection mode using a discoverable keyboard control and drags text
- **THEN** application mouse reporting is disabled and the terminal can select and copy text normally
- **AND** keyboard navigation remains usable and the operator can restore mouse activation and scrolling using the same discoverable control

#### Scenario: Offline and non-interactive operation
- **GIVEN** the control-plane is unavailable or the terminal is non-interactive
- **WHEN** the operator invokes `ctx tui`
- **THEN** an interactive session retains local workflows and identifies remote actions as unavailable, while a non-interactive invocation exits non-zero with scripted-command guidance

### Requirement: Task-Centric Home Screen, Stage Pipeline, and Predictable Navigation
The Go TUI SHALL present a task list and task detail with task identity, repository, branch, stage, checklist progress, and a contextual recommended action when applicable. It SHALL expose Spec & Tasks and Files & Checks as visible peer controls and a discoverable local-client action in place of embedded Chat. Task activation and controls SHALL behave consistently by keyboard and mouse; Enter SHALL activate the focused element, not an unrelated global action. Spec & Tasks SHALL expose documents, validation issues, and checklist editing; Files & Checks SHALL expose local changed files, diffs, and checks.

#### Scenario: Select a task and launch a local client
- **GIVEN** task A is open and task B is available
- **WHEN** the operator activates B by keyboard or mouse and chooses the local-client action
- **THEN** B opens and the operator can choose an available supported client for B's worktree without opening an embedded chat
- **AND** moving the task cursor alone does not run the primary action

#### Scenario: Inspect task work at compact size
- **GIVEN** a selected task has a validation issue and a failing check
- **WHEN** the operator narrows the terminal and opens the issue and check details
- **THEN** the relevant document and check output remain accessible and the selected task and navigation state are preserved

### Requirement: Guided Next-Step Action Bar and Branch-Aware Active Change Resolution
The Go TUI primary action SHALL use `ctxclient.ComputeNextStep` for the selected task, resolving the active change by session slug, branch or worktree name, then most recently modified active change. It SHALL display the action and reason, invoke the existing workflow, and distinguish readiness to archive from completed archive.

#### Scenario: Ready specification advances to implementation
- **GIVEN** the selected task is in `spec` with a valid authored change
- **WHEN** the operator activates Start Implementation
- **THEN** the TUI revalidates the change, sets the phase to `implement`, refreshes the context brief, and offers local-client handoff for that task rather than opening embedded chat
- **AND** failed validation keeps the phase at `spec` and displays actionable issues

### Requirement: One-Key Default Agent Launch and Non-Secret Local UX Preferences
The Go TUI SHALL offer a discoverable choice of available supported local interactive clients, including the configured default when available, and SHALL retain an explicit default-client preference in the existing non-secret configuration file. A shortcut MAY launch the configured default directly if a discoverable client choice remains available. Launch SHALL preserve hooks and terminal handoff. Bearer tokens and secrets MUST NOT be persisted in preferences.

#### Scenario: Choose a client without exposing secrets
- **GIVEN** a default client is configured and a bearer token is held in memory
- **WHEN** the operator chooses another available client for a selected worktree
- **THEN** the chosen client launches with the worktree hooks and the preference file contains no bearer token

### Requirement: Guided Transition from Analytics/Architecture Task to Code Implementation
The Go TUI SHALL identify an eligible code target, validate the source change, and use the existing linked-task transition including task context materialization before offering local-client handoff for the resulting code worktree.

#### Scenario: Transitioning an analytics or architecture task into code implementation
- **GIVEN** a task created in an analytics or architecture repository has a valid OpenSpec change and linked task metadata
- **WHEN** the operator selects a code repository and confirms Start Implementation
- **THEN** the TUI creates or activates the linked code worktree, preserves `task_key`, `task_repo_role`, `task_doc_path`, and `task_uri` in `.context/session.json`, materializes the task document and available context pack into `.context/materials/`, and offers local-client handoff in implementation phase
- **AND** a failure is reported against the source task

#### Scenario: Transitioning a code task from spec phase to implement phase validates OpenSpec
- **GIVEN** a code worktree in `phase = spec` with an active OpenSpec change
- **WHEN** the operator triggers Move to Implement
- **THEN** the TUI validates the change, blocks invalid transitions with actionable issues, or sets `phase = implement` and updates the stage when valid

## REMOVED Requirements

### Requirement: Embedded In-TUI Agent Chat Without External Terminal Switch
**Reason**: The Go TUI replaces embedded agent turns with operator-selected local interactive clients; OpenTUI chat is unaffected.
**Migration**: The Go TUI SHALL inventory entry points, prompt screening, hooks, cancellation and task/agent-owned conversation data; map workflows to client handoff and document data access and disposition without silent deletion. Resolve unsupported workflows before implementation.

#### Scenario: Retire Go embedded chat safely
- **GIVEN** the replacement handoff and migration safeguards are available
- **WHEN** embedded chat is removed from the Go TUI
- **THEN** its workflows are mapped to local clients and OpenTUI chat remains unchanged

## ADDED Requirements

### Requirement: Discoverable and Recoverable Go TUI Actions
The existing Go `ctx tui` SHALL expose context-appropriate actions with discoverable labels and shortcuts, keyboard navigation, visible focus, and a consistent way to cancel overlays. Cancellation SHALL return focus to the originating context without discarding an unsubmitted draft. Existing workflows and documented shortcuts SHALL remain available or have a discoverable compatibility mapping.

#### Scenario: Find and cancel an action
- **GIVEN** an operator has an unsubmitted proposal draft and opens the action surface
- **WHEN** the operator searches actions and cancels without executing one
- **THEN** focus returns to the draft with its text intact and no mutation is sent

#### Scenario: Existing workflow remains reachable
- **GIVEN** an operator needs to validate an OpenSpec change or manage a worktree
- **WHEN** the operator navigates using documented shortcuts or the action surface
- **THEN** the existing operation is reachable and invokes the same underlying workflow with the selected worktree

### Requirement: Responsive and Accessible Operator Presentation
The TUI SHALL adapt to terminal resizing while preserving task context, focus, and drafts, and SHALL provide access to the same actions on narrow and wide terminals. Focus and operation status MUST be distinguishable without relying on color alone.

#### Scenario: Resize during a draft
- **GIVEN** an operator is editing a task-scoped draft in a wide terminal
- **WHEN** the terminal becomes narrow and then wide again
- **THEN** the draft and task selection remain intact, focus is identifiable without color, and the same actions remain reachable

### Requirement: Task-Scoped Operation Feedback
The TUI SHALL keep navigation responsive while remote requests and local checks run, identify the originating task and worktree for their results, and show running, success, failure, cancellation, and unknown-outcome states. It MUST NOT silently replay a non-idempotent operation after an unknown outcome.

#### Scenario: Switch tasks while checks run
- **GIVEN** checks start for worktree A and the operator switches to worktree B before they complete
- **WHEN** the checks finish
- **THEN** the UI remains responsive and attributes the result to A without changing B's state

#### Scenario: Mutation outcome is unknown
- **GIVEN** an approval request was sent and the connection drops before a response
- **WHEN** the TUI reports the outcome
- **THEN** it displays an unknown-outcome notice and a way to refresh authoritative state without silently resending approval

### Requirement: Preserve Offline and Governance Safety
The TUI SHALL preserve local SDD operations in offline mode and clearly identify unavailable remote actions. It MUST retain role restrictions and explicit exact-hash and revision confirmations for governance actions, and MUST NOT expose bearer tokens or raw secrets in UI status or logs.

#### Scenario: Offline and role-restricted actions
- **GIVEN** the control-plane is offline or the actor lacks the required role
- **WHEN** the operator navigates local workflows and attempts a remote governance action
- **THEN** local operations remain usable, the remote action is clearly unavailable or fails visibly, and no unauthorized approval is sent

#### Scenario: Approval retains exact confirmation
- **GIVEN** an authorized admin selects a specification revision and hash
- **WHEN** the admin approves it through the improved interface
- **THEN** the UI requires explicit confirmation of the selected exact hash and revision before sending the existing approval request

### Requirement: Independent UX Implementation
The Go TUI MAY use Crush as high-level UX inspiration but MUST be independently implemented without copying Crush FSL-licensed source, tests, assets, or branding. A Crush fork or incorporation of its code MUST require separate license review and approval before work begins.

#### Scenario: Implementation provenance review
- **GIVEN** an implementation change proposes TUI improvements inspired by Crush
- **WHEN** the change is reviewed before merge
- **THEN** reviewers verify the implementation is independent and contains no copied Crush code or assets, or block the change pending separate license review and approval for a proposed fork or incorporation
