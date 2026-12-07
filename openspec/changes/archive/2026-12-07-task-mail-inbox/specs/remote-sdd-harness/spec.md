# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Адресная доставка почтовых уведомлений SSE в `harnessd` без пробуждения от обычных реплик
When `harnessd` receives `task_message.posted` or `action_page.responded` events from the `recovery.v1` SSE stream, it SHALL route `BeforeTurn` notices only to local sessions whose `ActorID` matches the event's addressed actor(s) (falling back to broadcast only when no actor targeting metadata is present), and SHALL NOT inject wakeup notices for plain `reply` messages to unrelated agents.

#### Scenario: Адресное уведомление доставляется только адресату, а обычная reply не будит чужого агента
- **GIVEN** в `harnessd` зарегистрированы две локальные сессии: `dev-1` и `dev-2`
- **WHEN** приходит событие `task_message.posted` с `kind=question` для `recipient_actor_id=dev-1`, затем событие `task_message.posted` с `kind=reply` от `dev-1` для `dev-2`, и затем `action_page.responded` по странице, созданной `dev-1`
- **THEN** `dev-1` получает уведомление о вопросе и об ответе на свою страницу, `dev-2` не получает чужие уведомления и не получает пробуждающее уведомление от обычной `reply`, а сами уведомления содержат только метаданные без сырого текста переписки.
