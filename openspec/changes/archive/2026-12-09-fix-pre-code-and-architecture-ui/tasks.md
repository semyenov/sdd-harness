# Tasks: fix-pre-code-and-architecture-ui

- [x] 1. Расширить сброс `pre code, .tg-body pre code` и обновить стили `.tg-arch-card`, `.tg-arch-card code`, `.tg-arch-mermaid` в `internal/api/templates/styles.css`.
- [x] 2. Добавить CSS-контрактные проверки для `pre code` и `/architecture` в `internal/api/editorial_ui_test.go` и прогнать `go vet ./...`, `go test -race ./internal/api/...`.
