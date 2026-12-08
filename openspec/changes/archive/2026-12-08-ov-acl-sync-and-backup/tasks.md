# Tasks: ov-acl-sync-and-backup

- [x] 1. Добавить интерфейсы `ACLAdmin`, `PackManager`, валидатор `ValidateOVPackFilename` и реализацию в `internal/openviking/acl_pack.go` с unit-тестами в `internal/openviking/acl_pack_test.go`
- [x] 2. Реализовать Huma v2 эндпоинты `/api/v1/openviking/acl*`, `/api/v1/openviking/backup` и `/api/v1/openviking/restore` в `internal/api/openviking_acl_backup.go` (подключение в `internal/api/server.go`) с проверкой `requireAdminHumanActor`, `audit_events` и тестами в `internal/api/openviking_acl_backup_test.go`
- [x] 3. Добавить методы клиента в `internal/ctxclient/openviking_acl_backup.go` и операторскую CLI-команду `ctx ov-admin` в `cmd/ctx/ov_acl_backup_cmd.go` (`cmd/ctx/main.go`)
- [x] 4. Выполнить `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/... ./internal/api/... ./cmd/ctx/...` и `ctx agent spec validate`
