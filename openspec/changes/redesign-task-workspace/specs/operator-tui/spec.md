# Capability: operator-tui

## ADDED Requirements

### Requirement: Opt-In OpenTUI Task Workspace
The project SHALL provide an opt-in OpenTUI client for the selected task with a transcript, composer, task picker, and specification, changes, and checks inspector. Local worktree and agent operations SHALL be performed through the Go CLI boundary.

#### Scenario: Operator starts from the composer and discovers commands
- **GIVEN** the client has selected its initial task
- **WHEN** the operator opens the command palette with Ctrl+P or types a slash command in the focused homepage composer
- **THEN** the client shows matching actions in place and executes the selected action locally. An ordinary prompt opens the task session, and Ctrl+O opens the separate task picker

#### Scenario: Operator finds a task and keeps context on resize
- **GIVEN** multiple managed tasks and a terminal wide enough for a split view
- **WHEN** the operator selects a task, opens its inspector, and resizes to a narrower terminal
- **THEN** the selected task and inspector section stay visible, and the operator can return to the same transcript and composer with one Escape

#### Scenario: Typing in the composer preserves navigation and draft state
- **GIVEN** the composer has focus and contains a draft for task A
- **WHEN** the operator types ordinary letters, switches to task B through the picker, and returns to A
- **THEN** letters stay in the composer, each task has an independent draft, and the current focus is visible

#### Scenario: Operator switches, closes, and restores session tabs
- **GIVEN** multiple task sessions are open with independent drafts or live operations
- **WHEN** the operator cycles between tabs, closes one, and restores it
- **THEN** the selected task changes without opening a picker, and restoring a tab recovers its draft, transcript, and latest activity

#### Scenario: Operator reads a diff and inspects a finished tool call
- **GIVEN** a task has a changed file and a tool invocation is streaming in the transcript
- **WHEN** the operator opens the changed file or expands the completed tool row
- **THEN** the file uses the main reading pane with additions and deletions distinguished, and the tool row expands its details without duplicating the invocation

#### Scenario: Operator creates a task and inspects its actual files
- **GIVEN** a managed repository is available in the workspace
- **WHEN** the operator creates a task, opens its specification, and toggles a checklist item
- **THEN** the Go bridge creates the OpenSpec artifacts, returns the task as the active selection, and refreshes the specification and Git panes with that task's changes

#### Scenario: Operator opens documents and works through the checklist independently
- **GIVEN** a selected OpenSpec task has documents and unchecked items in `tasks.md`
- **WHEN** the operator opens Documents and then opens Checklist
- **THEN** Documents offers files to read, Checklist offers items to toggle and shows progress, and the portfolio task picker lists tasks independently of both views

#### Scenario: Find a document by its parent directory
- **GIVEN** multiple documents with the same basename in the selected task
- **WHEN** the operator filters Documents by a directory, opens a match, and returns
- **THEN** the filtered list and selection are restored, and Escape clears the filter before leaving Documents

#### Scenario: Background work finishes during navigation
- **WHEN** a task operation fails after the operator switches tasks
- **THEN** its error remains with the originating task and is discoverable in the task picker, including when its tab is closed

#### Scenario: A late discovery reply respects a newer selection
- **WHEN** task creation or transition triggers discovery and the operator selects another task before discovery returns
- **THEN** the newer selection, draft, and open view remain active

#### Scenario: Rerun a check from its output
- **WHEN** the operator opens a step and invokes Ctrl+T in its output pane
- **THEN** the workspace runs only this step, displays its reported result, exit code and elapsed time in place, and Escape returns to the selected step

#### Scenario: Discover actions for the current view
- **WHEN** the operator opens the command palette in Documents or in a check output
- **THEN** the palette offers the document path filter or the available single-step run action for that view

#### Scenario: An empty workspace leads to task creation
- **WHEN** discovery succeeds with zero tasks
- **THEN** the home panel offers task creation and opens the repository and title flow

#### Scenario: Create a task without losing form entries
- **GIVEN** one managed repository, creation opens the title field directly; with several, the operator chooses a repository
- **WHEN** the operator returns to the repository picker or corrects a missing title
- **THEN** the form retains the title, ticket, and rationale during the session, focuses the missing title on validation, and clears the draft after successful creation

#### Scenario: Next action follows the current task
- **WHEN** the operator invokes the next action
- **THEN** specification issues open Documents, failed verification opens the failing output, and a completed verification opens Checks for review without rerunning the plan

### Requirement: Task-Scoped Agent Turns
The preview client SHALL associate messages, draft input, conversation identifiers, and operations with the selected task and associate each agent conversation identifier with its agent. Cancellation SHALL stop the operation through Go and report one terminal outcome.

#### Scenario: Background response stays with its task
- **GIVEN** tasks A and B share one repository directory and A has a streaming turn
- **WHEN** the operator selects B while A keeps producing events and later returns to A
- **THEN** only A receives those events, B has its own conversation and draft, and cancelling from A ends A's operation

#### Scenario: Interrupted bridge leaves mutation outcome unknown
- **GIVEN** the client has sent a mutation to the Go bridge and has not received its terminal outcome
- **WHEN** the bridge exits and the client reconnects
- **THEN** the client shows the unknown outcome, reloads affected task state, and waits for an explicit operator retry before resubmitting the mutation

#### Scenario: Pi Go emits resumable embedded turns
- **GIVEN** the harness-patched Pi Go executable is installed
- **WHEN** an embedded turn runs and exposes its JSON session and text events
- **THEN** the Go adapter consumes those events, stores the session reference for that task and agent, and wires hooks using the executable's project configuration path

### Requirement: Task-Scoped Transition and Verification Results
The preview SHALL advance the exact selected and validated change. It SHALL show completion only when a passing full verification result matches the active task, plan digest, commit SHA, and pinned spec SHA.

#### Scenario: Transition pins the explicitly selected change
- **GIVEN** the target worktree contains multiple valid OpenSpec changes, including one before the selected change in sort order
- **WHEN** the operator advances the selected change to implementation
- **THEN** the resulting worktree binding identifies the selected change and its digest

#### Scenario: An archived pinned change keeps its own specification visible
- **GIVEN** a worktree is pinned to a former local change and contains a different active change
- **WHEN** the operator opens the spec inspector for the pinned task
- **THEN** the inspector shows its pinned materialized spec and omits the unrelated active change and checklist

#### Scenario: Partial or stale checks do not complete the task
- **GIVEN** a task with multiple checks and an active commit and pinned specification
- **WHEN** the operator runs only one passing check, or a full run finishes after its commit, plan, or specification changes
- **THEN** the results are displayed as partial or stale and the preview keeps the completion action unavailable
