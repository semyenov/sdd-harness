# Delta Specification: harnessd-merge-audit-and-spec-ergonomics (fix-lease-cli-self-conflict)

## ADDED Requirements

### Requirement: Исключение самоблокировки агента собственным CLI/takeover lease
`Engine.CheckWorktreeLeaseConflict` and `Engine.CheckAndClaimWorktreeLease` SHALL NOT treat synthetic CLI leases (`session_id` with prefix `ctx-cli-` belonging to the same actor) or claim-ready generic `agent` takeover leases (matching the worktree's `.ctx/session.json` `SessionID`) as a conflict against an incoming IDE agent session (`codex`, `agy`, `pi-go`), and SHALL allow the incoming agent session to claim local ownership. Conflicts with leases owned by a different actor or a different active IDE agent session SHALL continue to be blocked fail-closed.

#### Scenario: Агент Codex не блокируется собственным `ctx-cli-*` lease и `agent` takeover lease
- **GIVEN** в кэше удаленных leases присутствует активный lease того же актора `dev-1` с `session_id="ctx-cli-sdd-harness-feat-demo"` или локальный владелец имеет `agent_kind="agent"` и `session_id == sess.SessionID`
- **WHEN** `codex` вызывает инструмент в этом worktree (`PreToolUse` / `CheckAndClaimWorktreeLease`)
- **THEN** конфликт не возвращается, и локальное владение закрепляется за реальной сессией `codex`.

#### Scenario: Конфликт с чужим актором или другим активным агентом по-прежнему блокируется
- **GIVEN** worktree занят активной сессией `agy` (`session="agy-sess-1"`) или удаленным lease другого актора `dev-2`
- **WHEN** `codex` (`session="codex-sess-2"`) вызывает инструмент в этом worktree
- **THEN** `CheckAndClaimWorktreeLease` возвращает конфликт и блокирует инструмент.
