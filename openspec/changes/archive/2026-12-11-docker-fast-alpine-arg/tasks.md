# Tasks: docker-fast-alpine-arg

- [x] Обновить `deploy/docker/Dockerfile.control-plane.fast`: добавить `ARG ALPINE_IMAGE=alpine:3.21` и `FROM ${ALPINE_IMAGE}`.
- [x] Обновить `deploy/docker/docker-compose.fast.yml`: пробросить `ALPINE_IMAGE: ${ALPINE_IMAGE:-alpine:3.21}` в `services.ctx-serve.build.args`.
- [x] Проверить `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` со значением по умолчанию и с `ALPINE_IMAGE=alpine:latest`, а также прогнать `ctx agent check --dir .`.
