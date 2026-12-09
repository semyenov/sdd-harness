# Tasks: proposal-tasks-subscriptions

- [x] 1. Добавить миграцию `20261210010000_proposal_tasks_and_subscriptions.sql`, `sqlc`-запросы и реализовать `task_subscriptions` + `LinkProposalTask` в `PGStore` и `MemoryStore` с тестами паритета и PostgreSQL 17.
- [x] 2. Добавить `EventProposalApproved` в `internal/contracts`, реализовать идемпотентное создание задачи и двустороннюю связь `proposal_id <-> task_id` при утверждении `spec_delta`/`decision` в `approveProposalCore` с автоподпиской и публикацией `proposal.approved`.
- [x] 3. Реализовать REST API подписок (`GET/POST/DELETE /api/v1/tasks/{task_id}/subscriptions`), автоподписки (при создании задачи, отправке сообщения, lease heartbeat) и SSR-кнопку «Подписаться / Отписаться» в сайдбаре `/tasks/{id}` (с CSRF) + взаимные ссылки `proposal <-> task`.
- [x] 4. Добавить CLI-команды `ctx agent mail subscribe` и `ctx agent mail unsubscribe` (с автоподхватом `--task-id` из worktree) и клиентские методы в `internal/ctxclient`.
- [x] 5. Обновить `task_mail_messages.go`, `task_mail_inbox.go` (`scope=mine`) и `internal/harness/recovery_cursor.go` для доставки `proposal.approved` и сообщений человека (`author_kind=human`) всем активным и подписанным агентским сессиям контекста с сохранением anti-loop и fail-closed metadata-only формата.
- [x] 6. Написать автоматизированные тесты на каждый OpenSpec `Scenario:` (API, SSR UI, CLI, `CTX Daemon`, `MemoryStore`, PostgreSQL 17) и выполнить `make check`, `ctx agent arch check --dir .` и `make test-postgres`.
