# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Совместимость TargetURI в openviking.Find и доступность ollama в сети cp-internal
When `control-plane` queries `openviking.Find`, it SHALL pass `TargetURI: "viking://resources"` (without a trailing slash) so OpenViking accepts the search request with `200 OK`, and in `deploy/docker/docker-compose.fast.yml` the `ollama` service SHALL be attached to `cp-internal` so the isolated `openviking` container can reach `http://ollama:11434/v1` without exposing `openviking` to `agent-host`.

#### Scenario: Поиск openviking.Find использует нормализованный target_uri и ollama доступен из cp-internal
- **GIVEN** `control-plane` вызывает `openviking.Find` и используется `deploy/docker/docker-compose.fast.yml`
- **WHEN** отправляется `POST /api/v1/search/find` и проверяется конфигурация сетей Docker
- **THEN** в JSON-теле `Find` передается `"target_uri": "viking://resources"` без завершающего слэша, а сервис `ollama` подключен к `cp-internal`.
