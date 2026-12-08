# Proposal: Переключение локальных эмбеддингов OpenViking на нативный хостовый Ollama (`ov-host-ollama-metal`)

## Why

В локальном fast-стеке (`deploy/docker/docker-compose.fast.yml` + `deploy/docker/openviking.codex.conf`) контейнер `sdd-ollama` на macOS работает на CPU внутри Linux VM без ускорения Apple Silicon Metal GPU. В результате генерация эмбеддингов `bge-m3` для `POST /api/v1/search/find` занимает ~12–15 секунд и систематически превышает `semanticTimeout` (`1.8s`), из-за чего гибридный и семантический поиск деградируют до чистого FTS. Нативный хостовый `ollama` на macOS использует Metal GPU и отвечает за ~30–50 ms.

## What Changes

- В `deploy/docker/openviking.codex.conf` переключить `embedding.dense.api_base` на `http://host.docker.internal:11434/v1`.
- В `deploy/docker/docker-compose.fast.yml` удалить контейнер `ollama` (и его volume `ollama_data`, чтобы не конфликтовал с нативным процессом за порт `11434`) и подключить `openviking` к `cp-internal` + выделенной egress-сети `ov-egress` с `extra_hosts: ["host.docker.internal:host-gateway"]`, сохраняя полную изоляцию `openviking` от `sdd-net` и `agent-host`.
- В `internal/api/openviking_acl_test.go` обновить проверку fast-стека в `TestDockerConfigsIsolateAgentHostFromOpenViking`: убедиться, что `openviking.codex.conf` использует `host.docker.internal:11434/v1`, а `docker-compose.fast.yml` не подключает `openviking` к `sdd-net` и настраивает `host.docker.internal:host-gateway`.

## Non-Goals

- Изменение production-топологии `deploy/docker/docker-compose.yml` или `deploy/docker/openviking.conf.template`.
- Изменение кода `internal/openviking` или `internal/contextpack`.
