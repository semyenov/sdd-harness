# Capability: docker-runtime-and-proxy

## REMOVED Requirements

### Requirement: Сборка Web SPA (ui/web) внутри Dockerfile control-plane и целей Makefile web-*
`deploy/docker/Dockerfile.control-plane*` and `Makefile` SHALL no longer include the `oven/bun:1-alpine` `web-builder` stage, `/var/lib/sdd/web`, `CONTROL_PLANE_WEB_DIST_DIR`, or `web-install`/`web-build`/`web-test`/`web-dev`/`web-stage-fast` targets because browser action and review pages are rendered in pure Go directly inside `control-plane`.

#### Scenario: Чистая Go-сборка образа control-plane без Node/Bun
- **GIVEN** обновленные `deploy/docker/Dockerfile.control-plane*` и `Makefile`
- **WHEN** разработчик запускает `make check` или `make build-linux`
- **THEN** сборка и проверки выполняются без стадии `web-builder`, без копирования `/var/lib/sdd/web` и без `CONTROL_PLANE_WEB_DIST_DIR`.
