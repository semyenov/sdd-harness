# Design: auto-task-ticket-keys

## Architecture

### 1. Хелпер извлечения тикета из `change_slug` (`internal/store/task_ticket_key.go`)
- `extractTicketKeyFromSlug(slug string) string`:
  - Проверяет регулярное выражение `^([a-zA-Z]{2,10}-[0-9]+)(?:-|$)` на `strings.TrimSpace(slug)`.
  - При совпадении возвращает `strings.ToUpper(match[1])` (например, `riskint-169-oauth` -> `RISKINT-169`).
  - Обычные slug без числа в первом сегменте (`fix-nav-more-popover-position`, `wave-2-sessions`) возвращают `""`.

### 2. Генерация `SDD-<N>` в `MemoryStore` и `PGStore`
- **PostgreSQL (`20261209060000_auto_task_ticket_seq.sql` + `tasks_sessions_postgres.go`):**
  - Миграция создает `CREATE SEQUENCE IF NOT EXISTS task_ticket_seq START 1;`, выставляет ее значение на `COALESCE(MAX(substring(ticket_key FROM '^SDD-([0-9]+)$')::bigint), 0)` по таблице `tasks`, затем бэкфиллит `ticket_key` для всех строк с `ticket_key = ''` в порядке `created_at ASC, id ASC` (НЕ трогая `updated_at`).
  - В `PGStore.CreateTask`: если после `strings.TrimSpace(in.TicketKey)` и `extractTicketKeyFromSlug(in.ChangeSlug)` ключ пустой, в цикле (до 32 попыток) берется `nextval('task_ticket_seq')`, проверяется, что `SDD-<N>` не занят в `tasks` (через `NOT EXISTS` по `LOWER(ticket_key)`), и используется первый свободный `SDD-<N>`.
- **MemoryStore (`tasks_sessions_memory.go`):**
  - Поле `nextTicketNum int64` на `MemoryStore`.
  - В `createTaskLocked`: при пустом `ticketKey` после проверки `in.TicketKey` и `extractTicketKeyFromSlug(in.ChangeSlug)` инкрементирует `m.nextTicketNum`, пока `fmt.Sprintf("SDD-%d", m.nextTicketNum)` не станет свободным среди `m.tasks`.

## Code Map

- `internal/store/migrations/20261209060000_auto_task_ticket_seq.sql` -- создание `task_ticket_seq` и безопасный хронологический бэкфилл без изменения `updated_at`.
- `internal/store/schema/schema.sql` -- объявление `CREATE SEQUENCE task_ticket_seq;`.
- `internal/store/task_ticket_key.go` -- `extractTicketKeyFromSlug` и форматирование `SDD-<N>`.
- `internal/store/memory.go`, `internal/store/tasks_sessions_memory.go` -- счетчик `nextTicketNum` и автоприсвоение в `createTaskLocked`.
- `internal/store/tasks_sessions_postgres.go` -- автоприсвоение через `task_ticket_seq` в `CreateTask`.
- `internal/store/tasks_sessions_test.go` -- unit- и PG-тесты всех трех правил приоритета и отсутствия коллизий.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/store/... ./internal/api/... ./cmd/ctx`
- `ctx agent spec validate --dir <wt> --change auto-task-ticket-keys`
