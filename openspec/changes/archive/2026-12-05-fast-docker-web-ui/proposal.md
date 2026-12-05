# Proposal: Поставка Web UI в быстрые и локальные Docker-образы `control-plane` (`fast-docker-web-ui`)

## Why

В основном `deploy/docker/Dockerfile.control-plane` уже настроена multi-stage сборка и поставка `ui/web/dist` в `/var/lib/sdd/web` с переменной `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`. Однако быстрые и локальные образы `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local` (используемые целями `make reload-cp`, `make up-full-fast` и `make up-local` поверх контекста `.runtime/linux-bin`) копируют только Go-бинарник `control-plane` без `ui/web/dist`. Из-за этого пересборка через `make reload-cp` или `make up-full-fast` теряет Web UI на порту `control-plane`.

## What Changes

1. **Расширение `Makefile` (`web-stage-fast`, `reload-cp`, `up-full-fast`, `up-local`):**
   - Добавить цель `web-stage-fast: web-build`, которая синхронизирует собранный бандл `ui/web/dist` в `.runtime/linux-bin/web`.
   - Подключить `web-stage-fast` к зависимостям `reload-cp`, `up-full-fast` и `up-local`, сохраняя малый Docker-контекст `.runtime/linux-bin` и быструю пересборку.
2. **Обновление `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local`:**
   - Копировать `web` в `/var/lib/sdd/web` и выставить `ENV CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`.

## Non-Goals

- Никаких изменений Go-кода, схемы БД, API или исходников `ui/web/`.
- Никакого замедления `Dockerfile.control-plane.fast` за счет добавления установки Bun/зависимостей внутрь fast-образа (сборка `ui/web/dist` выполняется на хосте в `make web-build` за <1s).
