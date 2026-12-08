# Capability: sync-lease-from-ctx-agent

## ADDED Requirements

### Requirement: Синхронизация состояния lease worktree при выполнении `ctx agent task done`, `phase` и `checkpoint create`
When агент выполняет `ctx agent task done`, `ctx agent phase` или `ctx agent checkpoint create` с указанием `--dir <worktree>`, клиент SHALL best-effort отправлять обновленное состояние lease (`phase`, `tasks_done`, `tasks_total`, а для чекпоинта — `state="waiting"` и `waiting_page_id`) в `control-plane` для целевого worktree.

#### Scenario: Публикация чекпоинта и отметка задач обновляют lease целевого worktree
- **GIVEN** worktree с `tasks.md` (3/3 выполнено), `phase=review` и опубликованной страницей чекпоинта `page_id`
- **WHEN** вызывается `SyncWorktreeLeaseState` с `State="waiting"` и `WaitingPageID=page_id`
- **THEN** в `control-plane` отправляется запрос обновления lease с `phase="review"`, `tasks_done=3`, `tasks_total=3`, `state="waiting"` и `waiting_page_id=page_id`
