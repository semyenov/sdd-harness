# Proposal: Исправление TargetURI в openviking.Find и подключение ollama к сети cp-internal

## Why

После изоляции `openviking` в сеть `cp-internal` (Волна 4) и перехода `openviking.Find` на `TargetURI: "viking://resources/"` (Волна 1):
1. Контейнер `sdd-ollama` в `deploy/docker/docker-compose.fast.yml` остался только в `sdd-net`, из-за чего `sdd-openviking` не мог обращаться к `http://ollama:11434/v1` и ловил `EMBEDDING_WORK_FAILED`.
2. Сервер OpenViking отклоняет `POST /api/v1/search/find` с `target_uri: "viking://resources/"` (завершающий слэш) кодом `HTTP 400`, из-за чего `openviking_semantic` падал в `false`.

## What Changes

- В `internal/openviking/client.go` передавать в `ovsdk.FindOptions` нормализованный `TargetURI: "viking://resources"` (без завершающего слэша).
- В `deploy/docker/docker-compose.fast.yml` подключить сервис `ollama` к сети `cp-internal` (в дополнение к `sdd-net`), чтобы `openviking` всегда мог обращаться к `http://ollama:11434/v1`.
- Добавить проверки в `internal/openviking/client_test.go` (проверка `target_uri == "viking://resources"` в `Find`) и `internal/api/openviking_acl_test.go` (проверка `cp-internal` для `ollama` в `docker-compose.fast.yml`).

## Boundaries & Constraints

- **Always:**
  - Сохранять изоляцию `agent-host` от `cp-internal` и `openviking:1933`.
  - Сохранять ограничение поиска областью `viking://resources` (не `viking://user` и не `viking://agent`).
- **Ask First:**
  - Изменение схемы эмбеддингов или параметров VLM в `openviking.codex.conf`.
- **Never:**
  - Не подключать `agent-host` к `cp-internal`.

## Non-Goals

- Изменение `docker-compose.yml` (основная изоляция `cp-internal` уже настроена в Волне 4).
- Изменение `contextpack` или Web UI.
