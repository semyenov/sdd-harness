# Задачи: принудительное ведение агента, обязательный вывод данных и синхронизация контекста в harnessd

- [x] 1. Добавить детерминированный SDD-блок ведения, обязательный вывод данных и дедупликацию по отпечатку в `SessionStart` и `BeforeTurn` (`internal/harness/engine.go`), а также направляющие тексты отказов в `internal/harness/policy.go` с тестами в `internal/harness/harness_test.go`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 2. Добавить `OnFetchContextPack` (`POST /api/v1/context-pack`) в `internal/harness/daemon.go`, автоматическую синхронизацию на `SessionStart` и безопасное обновление/сохранение `.context/materials/` в `ApplyEventEffectsDurably` (`internal/harness/recovery_cursor.go`) с тестами в `internal/harness/daemon_test.go` и `internal/harness/reliability_daemon_test.go`.
  - Проверка: `go test -race ./internal/harness/...`
- [x] 3. Расширить `deploy/docker/patches/pigo-enforcing-hooks.patch` поддержкой `before_turn` (fail-closed + инжект системного контекста через `BeforeModelCallback`), обновить `WriteWorktreeHooks("pigo", ...)` в `internal/ctxclient/chat.go` и `deploy/docker/configs/pigo-config.json`, добавить тесты в `internal/ctxclient/ctxclient_test.go` и пересобрать локальный `bin/pi-go` + `~/.local/bin/pi-go`.
  - Проверка: `go test -race ./internal/ctxclient/...` и проверка применения патча и сборки `pi-go`
- [x] 4. Выполнить полную проверку `make check`, `go test -race ./cmd/harness-hook/...`, пересобрать `bin/` (`make build`), перезапустить локальный `harnessd` и заархивировать изменение.
  - Проверка: `make check` и `go test -race ./cmd/harness-hook/...`
