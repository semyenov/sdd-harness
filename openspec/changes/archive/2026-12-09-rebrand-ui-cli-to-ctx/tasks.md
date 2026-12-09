# Tasks: rebrand-ui-cli-to-ctx

- [x] 1. Обновить бренд и тексты в веб-UI (`internal/api/page_templates.go`, `internal/api/templates/*.html`, `internal/api/templates/ui_enhance.js`) и уведомлениях (`internal/harness/notify.go`): `SDD Harness` -> `CTX`, `control-plane` -> `CTX Hub`.
- [x] 2. Обновить пользовательские тексты и `help`-описания в CLI (`cmd/ctx/*.go`, `cmd/ctx-serve/*.go`) с сохранением всех флагов, env-переменных и `argv[0]`-совместимости.
- [x] 3. Обновить отображаемые имена в `openspec/architecture.yaml` (`CTX`, `ctx-hub`, `ctx-daemon`, `ctx-hook`) и в `README.md`.
- [x] 4. Добавить тесты регрессии бренда в `internal/api/rebrand_ctx_test.go`, прогнать `go vet ./...`, `go test -race ./internal/api/... ./internal/harness/... ./cmd/ctx/...`, `ctx agent arch check` и `ctx agent spec validate`.
