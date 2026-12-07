# Capability Delta: team-context-hub

## ADDED Requirements

### Requirement: Автоматическое закрытие открытых ActionPage при завершении задачи
When `PATCH /api/v1/tasks/{id}` transitions a task to status `done` or `archived`, `control-plane` SHALL automatically close all remaining `open` `ActionPage` records associated with that `task_id` (leaving already `answered` or `closed` pages and pages of other tasks untouched), recording `action_page.closed` audit events and `action_page.closed` SSE events honoring audience visibility.

#### Scenario: Перевод задачи в `done` закрывает только ее открытые ActionPage
- **GIVEN** у задачи `T1` есть одна открытая (`open`) и одна отвеченная (`answered`) `ActionPage`, а у задачи `T2` есть одна открытая `ActionPage`
- **WHEN** авторизованный участник переводит `T1` в статус `done` через `PATCH /api/v1/tasks/{T1}`
- **THEN** открытая страница `T1` переводится в статус `closed` с причиной завершения задачи, отвеченная страница `T1` остается `answered`, а открытая страница `T2` остается `open`
