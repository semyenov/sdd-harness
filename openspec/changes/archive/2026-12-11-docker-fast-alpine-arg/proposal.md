---
owned_paths:
  - deploy/docker/Dockerfile.control-plane.fast
  - deploy/docker/docker-compose.fast.yml
---

# Proposal: Параметризация базового образа ALPINE_IMAGE для быстрой локальной сборки ctx-serve

## Why

При запуске `make reload-cp` или `make up-full-fast` файл `deploy/docker/Dockerfile.control-plane.fast` жестко указывает `FROM alpine:3.21`. В средах с нестабильным доступом к Docker Hub (VPN, корпоративный прокси, `TLS handshake timeout`) сборка падает на этапе загрузки метаданных `alpine:3.21`, даже если локально уже кэширован другой тег Alpine (например `alpine:latest`) или доступно корпоративное зеркало registry.

## What Changes

- В `deploy/docker/Dockerfile.control-plane.fast` добавляется `ARG ALPINE_IMAGE=alpine:3.21` и `FROM ${ALPINE_IMAGE}`.
- В `deploy/docker/docker-compose.fast.yml` в секцию `services.ctx-serve.build.args` передается `ALPINE_IMAGE: ${ALPINE_IMAGE:-alpine:3.21}`.

## Boundaries & Constraints

- **Always:**
  - Сохранять значение по умолчанию `alpine:3.21`, чтобы существующие сценарии без переменной окружения `ALPINE_IMAGE` работали без изменений.
  - Не менять entrypoint, пользователя (`sdd`, uid 10001), порт (`8080`) и набор пакетов (`git ca-certificates wget`).
- **Ask First:**
  - Если потребуется менять production `Dockerfile` или базовые образы других сервисов (`postgres`, `openviking`).
- **Never:**
  - Не ломать совместимость с `docker-compose.yml` и `Makefile` (`reload-cp`, `up-full-fast`).

## Non-Goals

- Изменение production `deploy/docker/Dockerfile.control-plane` или `docker-compose.yml`.
- Настройка Docker Daemon `registry-mirrors` или прокси на хосте.
