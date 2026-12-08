# Tasks: ctx-setup-init-and-upgrade

- [x] 1. Добавить `embed_skills.go` (`//go:embed all:.agents/skills/sdd-harness/*.md`) и реализовать `SetupWorkstation` + `InitRepoHooks` в `internal/ctxclient/setup.go`
- [x] 2. Реализовать `UpgradeBinary` с fail-closed проверкой SHA-256 в `internal/ctxclient/upgrade.go` и подключить CLI-команды `ctx setup`, `ctx init`, `ctx upgrade` (`cmd/ctx/setup_cmd.go`, `init_cmd.go`, `upgrade_cmd.go`)
- [x] 3. Добавить тесты `internal/ctxclient/setup_test.go` (embedded skills, LaunchAgent/systemd генерация, переносимые hooks.json, fail-closed SHA-256 upgrade) и прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/ctxclient/...`, `go test ./cmd/ctx/...`
