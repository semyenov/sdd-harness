# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Доставка уведомлений об ответах страниц действий и решений в BeforeTurn через SSE
When `harnessd` receives `action_page.responded` or `workflow.decision_recorded` from the `control-plane` `recovery.v1` SSE stream, `harnessd` SHALL queue a bounded metadata-only notice on active sessions without overwriting unread `PendingDelta` context updates and inject that notice on the next `BeforeTurn` hook invocation.

#### Scenario: Уведомление об ответе на странице доставляется в BeforeTurn без потери PendingDelta
- **GIVEN** активная сессия worktree в `harnessd`, у которой уже есть непрочитанное обновление контекста `PendingDelta`
- **WHEN** через SSE поступает событие `action_page.responded` для страницы `<id>` и затем вызывается `BeforeTurn`
- **THEN** `BeforeTurn` возвращает в `InjectContext` и исходное обновление контекста, и уведомление об ответе по странице `<id>` с подсказкой `ctx agent page get --id <id>`, после чего очищает очередь уведомлений.
