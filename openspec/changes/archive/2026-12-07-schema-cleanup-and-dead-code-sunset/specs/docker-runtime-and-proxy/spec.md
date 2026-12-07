# Capability: docker-runtime-and-proxy

## MODIFIED Requirements

### Requirement: Стек Docker Compose из пяти сервисов
Локальная и серверная Docker-топология (`deploy/docker/docker-compose.yml`) SHALL включать пять сервисов: `postgres` (стандартный образ `${POSTGRES_IMAGE:-postgres:17}` без неиспользуемого расширения `pgvector`), `llm-proxy` (Bifrost), `openviking`, `control-plane` и `agent-host`, сохраняя изоляцию сети агентов, единственный шлюз `control-plane` для записи в OpenViking и совместимость с ранее примененными миграциями Goose.

#### Scenario: Стек из пяти сервисов запускается на стандартном PostgreSQL 17
- **GIVEN** `deploy/docker/docker-compose.yml` настроен на `${POSTGRES_IMAGE:-postgres:17}` для сервиса `postgres`
- **WHEN** запускаются сервисы и применяются миграции `00001`--`00013`
- **THEN** `control-plane` стартует и проходит все миграции без требования установленного расширения `pgvector`, сохраняя изоляцию сети агентов и единственный шлюз OpenViking.
