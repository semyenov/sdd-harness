# Tasks: tune-pgxpool-max-conns

- [x] 1. Добавить `DB_MAX_CONNS` (default 32), `DB_MIN_CONNS` (default 4) и `buildPoolConfig` в `cmd/control-plane/main.go` с переходом на `pgxpool.NewWithConfig`
- [x] 2. Добавить unit-тесты в `cmd/control-plane/main_test.go`, прогнать `go build ./...`, `go vet ./...`, `go test -race ./cmd/control-plane/...` и `ctx agent spec validate`
