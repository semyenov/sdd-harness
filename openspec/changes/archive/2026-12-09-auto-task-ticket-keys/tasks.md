# Tasks: auto-task-ticket-keys

- [x] **1.1 Добавить миграцию `internal/store/migrations/20261209060000_auto_task_ticket_seq.sql` и обновить `internal/store/schema/schema.sql`** -- создать `task_ticket_seq`, инициализировать ее от `MAX(SDD-N)` и хронологически бэкфиллить `ticket_key = ''` без изменения `updated_at`.
- [x] **1.2 Реализовать извлечение префикса из `change_slug` и автогенерацию `SDD-<N>` в `MemoryStore` и `PGStore`** -- добавить `internal/store/task_ticket_key.go`, обновить `memory.go`, `tasks_sessions_memory.go` и `tasks_sessions_postgres.go`.
- [x] **1.3 Добавить автотесты в `internal/store/tasks_sessions_test.go` и выполнить верификацию** -- проверить явный `ticket_key`, извлечение `RISKINT-169` из `change_slug`, автогенерацию `SDD-<N>` с обходом занятых номеров и прогнать `go vet` + `go test -race`.
