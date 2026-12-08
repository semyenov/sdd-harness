# Tasks: team-dx-notify-and-onboarding-ui

- [x] 1. Реализовать `DesktopNotifier` (`internal/harness/notify.go`, `notify_test.go`) с дедупликацией и безопасной передачей аргументов `osascript`/`notify-send`, подключить в SSE-обработчик `internal/harness/daemon.go`
- [x] 2. Добавить middleware `X-SDD-Version` в `internal/api/router.go` и одноразовую команду онбординга с кнопкой копирования в `internal/api/team_page.go` / `internal/api/templates/team.html`
- [x] 3. Добавить тесты и прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/harness/...`, `go test ./internal/api/...`
