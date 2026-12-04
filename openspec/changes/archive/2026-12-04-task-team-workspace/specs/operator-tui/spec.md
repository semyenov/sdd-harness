## ADDED Requirements
### Requirement: Task and team workspace
Operators SHALL navigate between a task and the team knowledge base, share pinned versions across checkouts and review proposals by exact digest.
#### Scenario: Browse knowledge
- **WHEN** an operator opens Team and selects a search hit
- **THEN** the workspace displays the selected edition or reports a version conflict
#### Scenario: Share a pinned version
- **WHEN** a colleague opens the same task after its source changes
- **THEN** the previously pinned version remains accessible
#### Scenario: Publish a decision
- **WHEN** a reviewer approves the exact proposal revision
- **THEN** a recoverable publication makes the decision discoverable in the team knowledge base
