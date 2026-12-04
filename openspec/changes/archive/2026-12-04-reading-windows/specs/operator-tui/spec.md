## ADDED Requirements
### Requirement: Independent reading windows
Operators SHALL open read-only snapshots and keep reading windows when returning to the workspace.
#### Scenario: Compare two sources
- **WHEN** an operator opens two sources and enables comparison on a wide terminal
- **THEN** both are visible, and narrowing the terminal shows the focused window
#### Scenario: Return to work
- **WHEN** an operator searches a window and returns to the workspace
- **THEN** the draft remains intact and reopening the reader retains its search
