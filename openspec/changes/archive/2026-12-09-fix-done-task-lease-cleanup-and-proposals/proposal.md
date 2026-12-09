# Proposal: fix-done-task-lease-cleanup-and-proposals

## Why

Визуальный аудит Web UI (`/tasks`, `/agents`, `/proposals`) выявил два P0-дефекта состояния:
1. У завершенных задач (`status = done`, например `SDD-117`, `SDD-118`) в `/tasks` одновременно отображаются `Завершена` и активный бейдж `Агент · Ждет ответа · Ревью`, а на `/agents` висят их неотпущенные `agent_leases`, искусственно завышая счетчик `Агенты` в шапке.
2. Предложения со статусом `publishing`, публикация которых в OpenViking оборвалась по таймауту/502, остаются в `/proposals` с вводящей в заблуждение меткой `Публикуется` без указания на прерванную публикацию и необходимость повтора.

## What Changes

- В `internal/store/tasks_sessions_memory.go` и `internal/store/tasks_sessions_postgres.go`: при переходе задачи в статус `done` или `archived` в `UpdateTask` автоматически освобождать все связанные активные `agent_leases` (`state = 'released'`, `waiting_page_id = NULL`, `expires_at = LEAST(expires_at, now)`) и переводить соответствующие `agent_sessions` в `idle` (если у сессии нет других активных lease).
- В `internal/api/tasks_page.go`: не прикреплять живой бейдж агента к задачам в статусе `done` или `archived`.
- В `internal/api/decision_actions.go` / `internal/api/templates/proposals.html`: для предложений в статусе `publishing`, созданных более 5 минут назад, отображать понятный статус `Публикация прервана` (с подсказкой повторить согласование/публикацию).
- Добавить unit-тесты в `internal/store/tasks_sessions_test.go` и `internal/api/editorial_ui_test.go`.

## Boundaries & Constraints

- **Always:**
  - Сохранять транзакционность в `PGStore.UpdateTask` (освобождение `agent_leases` выполняется в той же транзакции, что и перевод задачи в `done`/`archived`).
  - Не менять схему БД и существующие HTTP-контракты.
- **Ask First:**
  - Если потребуется менять статус `publishing` в PostgreSQL на новый enum-статус.
- **Never:**
  - Не трогать `styles.css`, `ui_enhance.js`, `specs_page.go`, `inbox_page.go`, `architecture_*.go` (заняты параллельной волной `web-ui-visual-audit-polish`).

## Non-Goals

- Переработка визуальной верстки других страниц (выполняется в параллельном изменении `web-ui-visual-audit-polish`).
