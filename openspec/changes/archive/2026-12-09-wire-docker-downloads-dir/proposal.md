---
wave: 1
depends_on: []
owned_paths:
  - Makefile
  - deploy/docker/docker-compose.yml
---
# Proposal: Раздача релизов dist/latest через Docker CTX Hub (wire-docker-downloads-dir)

## Why

Сейчас `ctx upgrade` и `/install.sh` обращаются к `/downloads/checksums.txt` на сервере `ctx-serve`, но в `deploy/docker/docker-compose.yml` не задана переменная `CTX_DOWNLOADS_DIR` и не примонтирован каталог с собранными бинарниками, а `make release` складывает артефакты только в `dist/$(VERSION)/` без стабильного каталога `dist/latest/`.

## What Changes

1. В `Makefile`:
   - Цель `release` дополнительно обновляет реальный каталог `dist/latest/` (копирует `ctx-*` и `checksums.txt`, без симлинка, чтобы bind-mount в Docker работал на macOS и Linux).
   - Цель `reload-cp` гарантирует существование каталога `dist/latest` (`mkdir -p dist/latest`) до запуска `docker compose`.
2. В `deploy/docker/docker-compose.yml`:
   - В сервисе `control-plane` задать `CTX_DOWNLOADS_DIR: /var/lib/ctx-downloads` и смонтировать `../../dist/latest:/var/lib/ctx-downloads:ro`.

## Impact

- После `make release && make reload-cp` команды `ctx upgrade` и `curl -fsSL <hub-url>/install.sh | sh` работают из коробки против локального или командного Docker CTX Hub.
