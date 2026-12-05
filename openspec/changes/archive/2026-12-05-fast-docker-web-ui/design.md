# Design: Поставка Web UI в `Dockerfile.control-plane.fast` и `Dockerfile.control-plane.local`

## Архитектура

`deploy/docker/docker-compose.fast.yml` и `deploy/docker/docker-compose.local.yml` собирают `control-plane` из легкого контекста `.runtime/linux-bin`, куда `make build-linux` складывает кросс-скомпилированный бинарник.

Чтобы сохранить скорость пересборки (`make reload-cp`, `make up-full-fast`, `make up-local`) и не копировать `node_modules` в Docker-контекст:
1. В `Makefile` добавляется цель `web-stage-fast: web-build`, очищающая `.runtime/linux-bin/web` и копирующая туда актуальный `ui/web/dist`.
2. Цели `reload-cp`, `up-full-fast` и `up-local` зависят от `web-stage-fast` наряду с `build-linux`.
3. В `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local` добавляются:
   - `COPY web /var/lib/sdd/web`
   - `ENV CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`

### Затрагиваемые файлы
- `Makefile`
- `deploy/docker/Dockerfile.control-plane.fast`
- `deploy/docker/Dockerfile.control-plane.local`

## Стратегия верификации

1. Выполнить `make build-linux web-stage-fast` и проверить наличие `.runtime/linux-bin/control-plane` и `.runtime/linux-bin/web/index.html`.
2. Выполнить `docker build -f deploy/docker/Dockerfile.control-plane.fast .runtime/linux-bin` и `docker build -f deploy/docker/Dockerfile.control-plane.local .runtime/linux-bin` (или проверить структуру Dockerfile + `make check` и `ctx spec validate`).
3. Проверить `GIT_CONFIG_GLOBAL=/dev/null make check` в worktree.
