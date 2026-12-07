# Capability Delta: remote-sdd-harness

## ADDED Requirements

### Requirement: Кросс-worktree защита от параллельного редактирования одного файла (`file_overlap_conflict`) и peer-to-peer координация в `harnessd`
`harnessd` `Engine` SHALL maintain an in-memory map of touched relative file paths and peer metadata (`task_id`, `agent_kind`, `session_id`) per active feature worktree (updated immediately on write `PostToolUse` and refreshed asynchronously from git state in the background lease loop without adding I/O to the hot `PreToolUse` path). When an agent invokes a write tool (`PreToolUse`) targeting a repository file `relPath` (excluding isolated per-change paths under `openspec/changes/`, `.ctx/`, `.context/`, `.agents/`, `.codex/`, `.pi-go/`) that is already touched by another active feature worktree of the same repository, `Engine` SHALL deny the call with `status="file_overlap_conflict"` and a sanitized reason naming the conflicting logical `worktree_key` without leaking host filesystem paths; when the peer worktree has a bound `task_id`, the denial reason SHALL include the peer `task_id` and a `ctx agent mail send --task-id <peer_task_id> --kind consult` coordination hint. Furthermore, `SessionStart`/`BeforeTurn` guidance (`Linked worktrees/tasks:`) SHALL compactly surface peer `task_id` and up to 3 in-memory touched files per linked feature worktree within the 1800-byte guidance budget.

#### Scenario: Вторая сессия блокируется при попытке редактировать файл соседа и получает команду связи по `task_id`
- **GIVEN** в одном репозитории активны два связанных worktree `.worktrees/feat-a` (привязанный к `task_id`) и `.worktrees/feat-b` в `phase=implement`, и в `.worktrees/feat-a` уже изменен `internal/api/inbox_page.go`
- **WHEN** агент в `.worktrees/feat-b` вызывает `PreToolUse` `edit_file` для `internal/api/inbox_page.go`, а затем для непересекающегося `internal/api/team_page.go` и `openspec/changes/b/tasks.md`
- **THEN** редактирование `internal/api/inbox_page.go` отклоняется с `DecisionDeny` (`status="file_overlap_conflict"`) с указанием логического ключа `feat/a`, `task_id` соседа и команды `ctx agent mail send --task-id <peer_task_id> --kind consult` без утечки абсолютного пути хоста, а редактирование `internal/api/team_page.go` и `openspec/changes/b/tasks.md` разрешается (`DecisionAllow`)

#### Scenario: Очистка блокировки после удаления или очистки первого worktree и показ файлов соседа в `Linked worktrees/tasks`
- **GIVEN** `.worktrees/feat-a` ранее изменил `internal/api/inbox_page.go`
- **WHEN** выполняется фоновое обновление `RefreshTouchedFiles`, затем вызывается `SessionStart` в `.worktrees/feat-b`, после чего `.worktrees/feat-a` очищается или удаляется и снова вызывается `RefreshTouchedFiles`
- **THEN** до очистки `SessionStart` в `.worktrees/feat-b` показывает `internal/api/inbox_page.go` в `Linked worktrees/tasks:`, а после очистки/удаления `.worktrees/feat-a` устаревшая запись очищается и редактирование `internal/api/inbox_page.go` в `.worktrees/feat-b` разрешается (`DecisionAllow`)
