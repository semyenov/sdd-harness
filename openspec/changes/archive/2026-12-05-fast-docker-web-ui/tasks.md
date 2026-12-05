# Tasks: Поставка Web UI в быстрые и локальные Docker-образы (`fast-docker-web-ui`)

## Фаза 1: Обновление Dockerfile и Makefile

- [x] **1.1 Добавить цель `web-stage-fast` в `Makefile` и подключить ее к `reload-cp`, `up-full-fast` и `up-local`**
  - Файлы: `Makefile`
  - Действие: добавить `web-stage-fast: web-build` (копирует `ui/web/dist` в `.runtime/linux-bin/web`) и включить ее в `.PHONY` и зависимости `reload-cp`, `up-full-fast`, `up-local`.
  - Проверка: `make -n reload-cp up-full-fast up-local`

- [x] **1.2 Обновить `Dockerfile.control-plane.fast` и `Dockerfile.control-plane.local` для поставки `/var/lib/sdd/web`**
  - Файлы: `deploy/docker/Dockerfile.control-plane.fast`, `deploy/docker/Dockerfile.control-plane.local`
  - Действие: добавить `COPY web /var/lib/sdd/web` и `ENV CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`.
  - Проверка: `make build-linux web-stage-fast && test -f .runtime/linux-bin/web/index.html`

- [x] **1.3 Провалидировать OpenSpec и прогнать `make check`**
  - Файлы: `openspec/changes/fast-docker-web-ui/`
  - Действие: запустить `ctx spec validate --dir . --change fast-docker-web-ui` и `GIT_CONFIG_GLOBAL=/dev/null make check`.
  - Проверка: `GIT_CONFIG_GLOBAL=/dev/null make check`
