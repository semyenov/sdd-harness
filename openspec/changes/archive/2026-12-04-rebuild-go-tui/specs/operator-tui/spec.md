## ADDED Requirements

### Requirement: Independent default Go task workbench
The default interactive workbench SHALL use a newly implemented Go presentation and existing workflow operations; only explicit OpenTUI selection SHALL launch the unchanged preview. The Go UI SHALL contain no embedded conversation or prompt submission route.

#### Scenario: Choose default or preview
- **WHEN** an operator invokes `ctx tui` or explicitly invokes `ctx tui --opentui`
- **THEN** the former opens Go Home without requiring Bun and the latter invokes the existing preview launcher; failure of either does not silently select the other.

#### Scenario: Follow a task through review
- **GIVEN** two tasks in different worktrees
- **WHEN** the operator opens one task, checks its spec and checklist, runs its checks, then navigates back while checks complete
- **THEN** detail shows the selected stage and next action, Back restores focus and results belong only to the originating task. Team and System remain reachable without changing that task binding.

### Requirement: Verified local terminal handoff
The chooser SHALL identify the selected task, worktree, exact change and availability of Codex, agy and pigo. Handoff SHALL require explicit matching session bindings, fresh required context, an installed executable and verified required hooks. Discovery guesses MUST NOT authorize launch.

#### Scenario: Block unsafe or unavailable launch
- **WHEN** the executable is missing, a binding is missing, ambiguous or stale, harness setup fails, or required SessionStart/BeforeTurn delivery lacks a verified equivalent (including for pigo)
- **THEN** no client starts; display the specific reason and allow repair or another eligible choice without altering task ownership.

#### Scenario: Restore terminal after local client
- **WHEN** the operator confirms an eligible client
- **THEN** launch with existing SDD hooks in the bound worktree, giving the child the terminal; on spawn failure, cancellation or exit restore the workbench, show outcome and refresh originating state without submitting a turn or automatically retrying.

### Requirement: Reversible cutover without chat data migration
Replacement rollout SHALL preserve task, worktree and session metadata, shared clients and the separate export window required by improve-go-tui-experience.

#### Scenario: Replace and roll back the default
- **GIVEN** operators have had the documented migration release and export opportunity and parity tests pass
- **WHEN** the rebuilt binary is deployed and then reverted to the prior migration release
- **THEN** the same task bindings and session owners remain readable without conversion or automatic resume and explicit preview routing remains unchanged.
