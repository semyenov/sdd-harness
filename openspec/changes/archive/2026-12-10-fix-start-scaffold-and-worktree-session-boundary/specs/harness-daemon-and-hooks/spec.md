## MODIFIED Requirements

### Requirement: Git Worktree Boundary for Session Root Discovery

`findNearestSessionRoot` in `internal/harness` MUST stop walking upward at a `.git` worktree boundary (file or directory) and MUST NOT attach a worktree without `.ctx/session.json` to an unrelated ancestor directory's session file.

#### Scenario: Isolated worktree under ancestor with .ctx/session.json does not inherit ancestor session
- **GIVEN** a temporary parent directory containing `.ctx/session.json` and a nested git worktree directory containing `.git` without `.ctx/session.json`
- **WHEN** `findNearestSessionRoot` is called on a subdirectory inside the nested worktree
- **THEN** it returns `""` instead of the parent directory.
