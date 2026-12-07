# Tasks: Закрытие неактуальных страниц действий (`action-page-close`)

- [x] 1. Добавить миграцию `internal/store/migrations/00010_action_page_close.sql`, константу `ActionPageStatusClosed`, поля `ClosedBy`/`CloseReason`/`ClosedAt` и метод `CloseActionPage` в `internal/store/{interface.go,action_pages.go,action_pages_memory.go,action_pages_postgres.go}`.
- [x] 2. Реализовать `POST /api/v1/pages/{id}/close` (ACL, creator/admin guard, fail-closed скан `reason`, аудит) и отображение статуса `closed` на `/p/{id}`, `/inbox` и `/t/{task_id}` в `internal/api/{action_pages.go,task_mail.go,inbox_page.go,page_templates.go}`.
- [x] 3. Добавить команду `ctx agent page close --id <uuid> [--reason "..."]` и завершение `ctx agent page wait` при `status == closed` в `cmd/ctx/agent_page.go`.
- [x] 4. Закрепить обязательное правило публикации ссылки подтверждения (`ctx agent page create` + `wait`) и автозакрытия устаревших ActionPage (`ctx agent page close`) в `.agents/skills/sdd-harness/SKILL.md`, `step-02-spec.md` и `step-05-finalize-and-sync.md`.
- [x] 5. Написать автоматизированные тесты (`internal/api/action_page_close_test.go`, `internal/store/task_mail_test.go`, `internal/store/task_mail_pg_test.go`, `cmd/ctx/agent_page_close_test.go`) и прогнать `ctx agent check` и `ctx agent spec validate`.
