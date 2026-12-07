# Delta: remote-sdd-harness

## ADDED Requirements

### Requirement: Мульти-worktree маршрутизация, in-memory защита от lease-конфликта и асинхронный fail-open heartbeat в harnessd
When multiple active worktrees exist under `.worktrees/`, `harnessd` SHALL route `SessionStart`, `BeforeTurn`, and `Stop` by matching `req.SessionID` against registered sessions without allowing another session to overwrite an active worktree owner, SHALL deny mutating `PreToolUse` calls (`isWriteTool` or mutating shell excluding pure `ctx agent ...`) with `status=lease_conflict` strictly from in-memory local/cached remote lease state when another active session holds the worktree, and SHALL synchronize heartbeats and remote leases asynchronously in a fail-open background `leaseLoop` without adding synchronous network latency to hooks.

#### Scenario: Второй параллельный агент блокируется при попытке мутации чужого занятого worktree
- **GIVEN** в одном репозитории одновременно открыты два worktree (`feat-a` занят `agy`/`sess-a` и `feat-b` занят `codex`/`sess-b`)
- **WHEN** `codex`/`sess-b` запускает `BeforeTurn` из корня репозитория (маршрутизируется в свой `feat-b`), а затем пытается выполнить `edit_file` внутри `feat-a` либо выполнить `ctx agent lease takeover --dir feat-a`
- **THEN** `BeforeTurn` маршрутизируется в `feat-b` без захвата `feat-a`, `edit_file` в `feat-a` отклоняется с `DecisionDeny` (`status=lease_conflict`) без сетевых вызовов в хуке, а чистая команда `ctx agent lease takeover` разрешается.
