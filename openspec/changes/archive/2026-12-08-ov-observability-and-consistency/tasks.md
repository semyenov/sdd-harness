# Tasks: ov-observability-and-consistency

- [x] 1. Добавить интерфейсы `Observer`, `ConsistencyManager` и DTO в `internal/openviking/interfaces.go` и реализовать методы (`Status`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`, `CheckConsistency`, `Reindex`) в `internal/openviking/observer.go` с валидацией URI, circuit breaker, retry на `path_busy` и санитизацией ошибок
- [x] 2. Добавить unit-тесты в `internal/openviking/observer_test.go` на нормализацию статуса, фильтрацию задач, `CheckConsistency`/`Reindex`, path traversal URI, `409 path_busy` и санитизацию ошибок
- [x] 3. Реализовать Huma v2 эндпоинты `GET /api/v1/openviking/status`, `GET /api/v1/openviking/consistency` и admin-only `POST /api/v1/openviking/reindex` в `internal/api/openviking_ops.go` с подключением в `internal/api/server.go` и записью аудита `openviking.reindex`
- [x] 4. Добавить тесты RBAC, валидации URI, деградации OpenViking и аудита в `internal/api/openviking_ops_test.go`
- [x] 5. Добавить методы клиента в `internal/ctxclient/openviking_ops.go` и проверку `openviking_observer` в `internal/ctxclient/doctor.go` с тестами в `internal/ctxclient/auth_doctor_test.go`
- [x] 6. Добавить CLI-команды `ctx agent ov status|consistency` и `ctx ov status|consistency|reindex` в `cmd/ctx/ov_cmd.go` (`cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go`) и тесты в `cmd/ctx/ov_cmd_test.go`
- [x] 7. Выполнить `go mod tidy`, прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/openviking/... ./internal/api/... ./internal/ctxclient/... ./cmd/ctx/...` и `ctx agent check`
