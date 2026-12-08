# Design: Переключение локальных эмбеддингов OpenViking на нативный хостовый Ollama (`ov-host-ollama-metal`)

## Сетевая топология fast-стека

- В базовом `deploy/docker/docker-compose.yml` сервис `openviking` подключен только к `cp-internal` (`internal: true`), чтобы `agent-host` в сети `sdd-net` не имел прямого доступа к `openviking:1933`.
- Сеть с `internal: true` не имеет маршрута к шлюзу хоста (`host.docker.internal`).
- В `deploy/docker/docker-compose.fast.yml`:
  - Удаляется сервис `ollama` и том `ollama_data` (локальный `ollama serve` работает нативно на хосте на порту `11434`).
  - Для `openviking` удаляется `depends_on: ollama`, добавляется `extra_hosts: ["host.docker.internal:host-gateway"]` и сети `cp-internal` и `ov-egress` (обычный bridge без `agent-host`).
  - `agent-host` остается только в `sdd-net` и по-прежнему не может обращаться к `openviking:1933`.
- В `deploy/docker/openviking.codex.conf`:
  - `embedding.dense.api_base` меняется с `http://ollama:11434/v1` на `http://host.docker.internal:11434/v1`.

## Верификация

- `TestDockerConfigsIsolateAgentHostFromOpenViking` в `internal/api/openviking_acl_test.go` проверяет оба файла fast-стека (`docker-compose.fast.yml` и `openviking.codex.conf`) и инвариант отсутствия `sdd-net` у `openviking`.
