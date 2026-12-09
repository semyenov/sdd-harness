# Tasks: wire-docker-downloads-dir

- [x] 1. Обновить цели `release` и `reload-cp` в `Makefile` для заполнения и создания `dist/latest/`.
- [x] 2. Добавить `CTX_DOWNLOADS_DIR` и том `../../dist/latest:/var/lib/ctx-downloads:ro` в `deploy/docker/docker-compose.yml` и проверить валидность compose-файла.
