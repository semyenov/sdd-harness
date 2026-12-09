# Capability: ui-next-action-thread-and-agents

## ADDED Requirements

### Requirement: Unified next-action status on task thread and agents console
The system SHALL compute the primary next operator action using a single shared resolver (`resolveNextAction`) and render the same label and direct action link on both `/t/{id}` and `/agents` while enforcing ActionPage ACL boundaries.

#### Scenario: Open checkpoint shows review next action on both thread and agents
- **GIVEN** a task with an open visible ActionPage checkpoint and an active agent lease waiting on that page
- **WHEN** an authorized user requests `GET /t/{id}` and `GET /agents`
- **THEN** both pages render the next-action label `Ждет ревью -> открыть чекпоинт` linking directly to `/p/{page_id}`
- **AND** a user without ACL access to a restricted ActionPage does not receive the `/p/{page_id}` next-action link

#### Scenario: Open handoff shows acceptance next action on both thread and agents
- **GIVEN** a task with an open handoff (`status=open`), an active working agent lease, and no open ActionPage
- **WHEN** an authorized user requests `GET /t/{id}` and `GET /agents`
- **THEN** `GET /t/{id}` renders `Ждет принятия -> открыть передачу` linking to `#task-handoffs`
- **AND** `GET /agents` renders `Ждет принятия -> открыть передачу` linking to `/t/{id}#task-handoffs`

#### Scenario: File conflict shows conflict next action on both thread and agents
- **GIVEN** a task with an active agent lease reporting a non-empty `ConflictSummary`, and no open ActionPage or open handoff
- **WHEN** an authorized user requests `GET /t/{id}` and `GET /agents`
- **THEN** both pages render `Конфликт файлов -> открыть задачу` linking to `/t/{id}`

### Requirement: Separate stale heartbeat from working agents on agents console
The system SHALL exclude agent leases with a stale heartbeat (`IsStaleHeartbeat`) from the `working` count and filter on `/agents`, expose a dedicated stale count and filter, and render an explicit unconfirmed connection state label on stale cards.

#### Scenario: Stale working agent is excluded from working count and labeled as unconfirmed connection
- **GIVEN** one active working agent lease with a fresh heartbeat and one active working agent lease with a heartbeat older than 5 minutes
- **WHEN** an authorized user requests `GET /agents`, `GET /agents?filter=working`, and `GET /agents?filter=stale`
- **THEN** `GET /agents` shows `В работе` count `1`, `Без связи` count `1`, and renders `Связь не подтверждена` on the stale agent card
- **AND** `GET /agents?filter=working` includes only the fresh working agent and excludes the stale agent
- **AND** `GET /agents?filter=stale` includes only the stale agent
