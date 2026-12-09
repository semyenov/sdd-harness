# Tasks: fix-action-page-created-notify

- [x] 1. Добавить `EventActionPageCreated` в `internal/contracts/contracts.go` и публикацию события через `deps.Repo.AppendEvent` в `internal/api/action_pages.go` при `isNew == true`.
- [x] 2. Обновить `internal/harness/recovery_cursor.go` и `internal/harness/notify.go` (использовать `EventActionPageCreated`, фильтровать чужой `recipient_actor_id`, экспортировать `SendTestNotification`).
- [x] 3. Добавить команду `ctx notify test` в `cmd/ctx/notify_cmd.go` и зарегистрировать ее в `cmd/ctx/main.go`.
- [x] 4. Добавить тесты в `internal/api/action_page_notify_event_test.go` и `internal/harness/notify_test.go`, прогнать `go test`, `go vet`, `ctx agent arch check`.
