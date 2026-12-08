# Tasks: retry-builtin-skills-startup

- [x] 1. Добавить `publishBuiltinSkillsWithRetry` на `cenkalti/backoff/v5` в `cmd/control-plane/main.go` и подключить ее на старте `control-plane`
- [x] 2. Добавить unit-тесты в `cmd/control-plane/main_test.go`, прогнать `go build ./...`, `go vet ./...`, `go test -race ./cmd/control-plane/...` и `ctx agent spec validate`
