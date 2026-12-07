# Delta: remote-sdd-harness

## ADDED Requirements

### Requirement: Прицельное пробуждение и уведомление конкретной сессии агента при параллельной работе
When `action_page.responded` includes metadata `created_by_session`, `harnessd` SHALL match registered sessions by exact session identifier (`SessionID`, `AgentConversationID`, or `LastHookSessionID`) inside `FindWakeTargets` and `BroadcastNoticeForActors`, routing both wakeups and `PendingNotices` exclusively to the matching session when present, and falling back to `(actor_id, task_id)` only when no exact session match exists.

#### Scenario: Ответ на страницу одной из параллельных сессий будит только эту сессию
- **GIVEN** в `harnessd` одновременно зарегистрированы две параллельные сессии одного актора `dev-1`: `sess-1` (задача `T1`) и `sess-2` (задача `T2`)
- **WHEN** приходит событие `action_page.responded` с `created_by=dev-1` и `created_by_session=sess-2`
- **THEN** `harnessd` отправляет wakeup и добавляет `PendingNotice` исключительно в `sess-2`, не пробуждая и не засоряя `sess-1`.
