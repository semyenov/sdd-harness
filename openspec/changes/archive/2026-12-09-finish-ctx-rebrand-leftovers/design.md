# Design: Дочистка остатков ребрендинга CTX / CTX Hub / CTX Daemon

- Заменяем только видимые пользователю строки (`help`, `Summary`/`Hint` в `ctx doctor`, сообщения об ошибках CLI, systemd `Description`, OpenAPI `Info`, описания компонентов `openspec/architecture.yaml`).
- Сохраняем полную обратную совместимость: Go-модуль `github.com/sdd-harness/sdd-harness`, имена Go-пакетов, `id` C3-компонентов, env-переменные (`CONTROL_PLANE_URL`, `SDD_*`), MCP-имя `sdd-control-plane` и `X-OpenViking-User: control-plane`.
- Верификация: `go test ./cmd/ctx/... ./internal/ctxclient/... ./internal/api/...`, `go vet ./...`, `ctx agent arch check`.
