# Design: Параметризация ALPINE_IMAGE в fast Docker-сборке

## Architecture

Изменение затрагивает только локальный fast-контур сборки контейнера `ctx-serve` (`deploy/docker/`). Контракт `cmd/ctx-serve`, HTTP API, БД и OpenViking не меняются.

- `deploy/docker/Dockerfile.control-plane.fast` объявляет `ARG ALPINE_IMAGE=alpine:3.21` до первой инструкции `FROM` и использует `FROM ${ALPINE_IMAGE}`.
- `deploy/docker/docker-compose.fast.yml` пробрасывает переменную окружения хоста `ALPINE_IMAGE` (с fallback `alpine:3.21`) в `services.ctx-serve.build.args.ALPINE_IMAGE`.

## Code Map

- `deploy/docker/Dockerfile.control-plane.fast` -- добавление `ARG ALPINE_IMAGE=alpine:3.21` перед `FROM ${ALPINE_IMAGE}`.
- `deploy/docker/docker-compose.fast.yml` -- добавление `args: ALPINE_IMAGE: ${ALPINE_IMAGE:-alpine:3.21}` в `services.ctx-serve.build`.

## Spec Change Log

## Review Triage Log

## Verification Strategy

- `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` -- проверка валидности итогового Compose-конфига со значением по умолчанию и с `ALPINE_IMAGE=alpine:latest`.
- `ctx agent spec validate --dir . --change docker-fast-alpine-arg` -- валидация OpenSpec.
- `ctx agent check --dir .` -- проверка проекта.
