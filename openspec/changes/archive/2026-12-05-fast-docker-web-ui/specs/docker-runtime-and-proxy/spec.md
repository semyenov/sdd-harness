# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Поставка собранного Web UI в быстрых и локальных Docker-образах control-plane
`deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local` SHALL упаковывать предварительно собранный статический бандл `web` (подготовленный из `ui/web/dist` в `.runtime/linux-bin/web`) в `/var/lib/sdd/web` и устанавливать `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`. `Makefile` SHALL предоставлять цель `web-stage-fast` и выполнять ее перед `reload-cp`, `up-full-fast` и `up-local`, чтобы пересборка быстрого или локального контейнера `control-plane` сохраняла работоспособность командного Web UI.

#### Scenario: Быстрая пересборка control-plane сохраняет Web UI и открывает index.html
- **GIVEN** собранный Linux-бинарник `.runtime/linux-bin/control-plane` и актуальный бандл `ui/web/dist`
- **WHEN** выполняется `make web-stage-fast` и сборка по `deploy/docker/Dockerfile.control-plane.fast` или `deploy/docker/Dockerfile.control-plane.local`
- **THEN** `.runtime/linux-bin/web/index.html` копируется в образ по пути `/var/lib/sdd/web`, переменная `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web` задана в образе, и `control-plane` продолжает отдавать Web SPA без потери UI после `make reload-cp`, `make up-full-fast` или `make up-local`
