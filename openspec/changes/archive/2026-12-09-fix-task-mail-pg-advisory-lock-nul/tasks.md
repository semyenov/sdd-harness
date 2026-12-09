# Tasks: fix-task-mail-pg-advisory-lock-nul

- [x] 1. Добавить `taskMailQuotaLockKey` в `internal/store/task_mail_postgres.go` и использовать его вместо `"\x00"` в `PGStore.PostTaskMessage`.
- [x] 2. Добавить unit-тест `TestTaskMailQuotaLockKeyNoNULAndInjective` в `internal/store/task_mail_pg_test.go`.
- [x] 3. Прогнать `go vet ./...`, `go test -race ./internal/store/...`, `ctx agent arch check` и `ctx agent spec validate`.
