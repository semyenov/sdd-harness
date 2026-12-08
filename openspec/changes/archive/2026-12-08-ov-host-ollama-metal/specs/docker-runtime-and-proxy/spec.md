# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Локальные эмбеддинги OpenViking через хостовый Ollama с сохранением изоляции от agent-host
В локальной конфигурации fast-стека (`deploy/docker/docker-compose.fast.yml` и `deploy/docker/openviking.codex.conf`) `openviking` SHALL обращаться к нативному хостовому `ollama` через `http://host.docker.internal:11434/v1` (с `extra_hosts: ["host.docker.internal:host-gateway"]` и выделенной egress-сетью `ov-egress`), не подключаясь к сети `sdd-net`, чтобы сохранить полную сетевую изоляцию от `agent-host`.

#### Scenario: Fast-стек маршрутизирует эмбеддинги OpenViking на хостовый Ollama без доступа из agent-host
- **GIVEN** конфигурация локального fast-стека в `deploy/docker/docker-compose.fast.yml` и `deploy/docker/openviking.codex.conf`
- **WHEN** проверяется топология сетей и конфигурация эмбеддингов
- **THEN** `openviking.codex.conf` указывает `http://host.docker.internal:11434/v1`, `docker-compose.fast.yml` настраивает `host.docker.internal:host-gateway` и сети `cp-internal` + `ov-egress` для `openviking`, и `openviking` не подключен к `sdd-net`
