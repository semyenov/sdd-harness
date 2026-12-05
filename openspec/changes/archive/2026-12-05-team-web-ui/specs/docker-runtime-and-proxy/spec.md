# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Сборка и поставка Web SPA в контейнере control-plane и Makefile
`deploy/docker/Dockerfile.control-plane` SHALL собирать статический бандл `ui/web/dist` на отдельном этапе сборки (`oven/bun:1-alpine`) и копировать его в финальный образ `control-plane` с настройкой `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`, а `Makefile` SHALL предоставлять цели `web-install`, `web-build`, `web-test` и `web-dev` с включением `web-test` в `make check`, не нарушая stdlib-only инвариант `cmd/harness-hook` и сборку `make build` без предварительной сборки фронтенда.

#### Scenario: Финальный образ control-plane содержит собранный Web UI и сохраняет чистый Go-бинарник
- **GIVEN** исходный код `ui/web/` и `cmd/control-plane/` в репозитории
- **WHEN** выполняется сборка по `deploy/docker/Dockerfile.control-plane` или запуск `make web-build && make check`
- **THEN** `ui/web/dist/index.html` собирается и копируется в `/var/lib/sdd/web` в контейнере, `CONTROL_PLANE_WEB_DIST_DIR` указывает на этот каталог, `make check` прогоняет `go vet`, `go test -race`, `spec-validate`, `opentui-test` и `web-test`, а `go test ./cmd/harness-hook/...` подтверждает отсутствие сторонних зависимостей у хука
