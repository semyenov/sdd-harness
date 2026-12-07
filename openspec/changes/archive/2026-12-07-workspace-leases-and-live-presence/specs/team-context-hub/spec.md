# Delta: team-context-hub

## ADDED Requirements

### Requirement: Управление владениями worktree `agent_leases` с TTL, конфликтами и защищенным takeover
`control-plane` SHALL persist active agent worktree leases in `agent_leases` keyed by logical `worktree_key` (without storing raw host filesystem paths), SHALL expose `POST /api/v1/leases/heartbeat`, `POST /api/v1/leases/takeover`, `POST /api/v1/leases/release`, and `GET /api/v1/leases`, SHALL return `409 Conflict` with the current holder when another active unexpired session holds `worktree_key`, SHALL restrict `takeover` and `release` to the same `actor_id` or `RoleAdmin` (denying unrelated `member` and `viewer` actors with `403 Forbidden`), and SHALL emit metadata-only `agent_lease.updated` SSE events and `audit_events` on `takeover` and `release`.

#### Scenario: Конфликт двух параллельных сессий на одном worktree и безопасный takeover
- **GIVEN** активный lease `dev-1` (`agent_kind=agy`, `session_id=sess-1`) на `worktree_key=sdd-harness/feat-w2` с неистекшим TTL
- **WHEN** вторая сессия `dev-1` (`agent_kind=codex`, `session_id=sess-2`) вызывает `POST /api/v1/leases/heartbeat`, затем чужой `dev-2` вызывает `POST /api/v1/leases/takeover`, а затем `dev-1` (`sess-2`) вызывает `POST /api/v1/leases/takeover`
- **THEN** `heartbeat` от `sess-2` возвращает `409 Conflict` с держателем `sess-1`, `takeover` от `dev-2` отклоняется с `403 Forbidden`, а `takeover` от `dev-1` (`sess-2`) атомарно передает lease, записывает событие в `audit_events` и публикует metadata-only SSE `agent_lease.updated`.
