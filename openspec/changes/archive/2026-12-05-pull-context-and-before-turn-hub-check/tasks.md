# Задачи: pull-context-and-before-turn-hub-check

- [x] Убрать авто-материализацию `.context/materials/` из `SessionStart` и `BeforeTurn` и добавить `OnCheckHubUpdates` в `internal/harness/engine.go`
- [x] Реализовать быструю проверку `Daemon.checkHubUpdates` (`GET /api/v1/specs` + `GET /api/v1/proposals?status=approved`) в `internal/harness/daemon.go`
- [x] Переименовать локальный каталог состояния worktree `.context/` -> `.ctx/` с fallback-чтением старого `.context/` и добавить `/.ctx/` в `.gitignore`
- [x] Обновить тесты и `.agents/skills/sdd-harness/` под Pull-модель и `.ctx/`
- [x] Прогнать `make check` + `go test -race -count=1 ./cmd/harness-hook/...`, пересобрать локально и в Docker
