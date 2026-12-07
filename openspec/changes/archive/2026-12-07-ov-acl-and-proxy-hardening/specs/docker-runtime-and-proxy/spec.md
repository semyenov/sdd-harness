# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Изоляция agent-host от прямого доступа к OpenViking и серверная подстановка идентичности
When the Docker stack runs `agent-host`, `control-plane`, `llm-proxy`, and `openviking`, `agent-host` SHALL NOT have direct network access or `root_api_key` credentials to `openviking:1933` (routing all context access through `control-plane`), `control-plane` SHALL strip any client-supplied `X-OpenViking-*` headers and inject `X-OpenViking-User=<actor.ID>` and `X-OpenViking-Role=user` strictly from verified `actorFromCtx(ctx)` (keeping `admin` exclusively for system publishers/reconcilers), and OpenViking SHALL continue routing `embedding` and `vlm` traffic through `llm-proxy`.

#### Scenario: Анти-спуфинг заголовков X-OpenViking-* и понижение роли чтения
- **GIVEN** аутентифицированный участник `dev-1` с ролью `member` отправляет запрос к `control-plane` с поддельными заголовками `X-OpenViking-User: admin` и `X-OpenViking-Role: admin`
- **WHEN** `control-plane` выполняет read/search обращение к OpenViking
- **THEN** клиентские заголовки отбрасываются, в OpenViking уходит `X-OpenViking-User: dev-1` и `X-OpenViking-Role: user`, а при `actor == nil` или `!actor.Active` запрос отклоняется fail-closed.

#### Scenario: Отсутствие прямого write/admin доступа из agent-host и запрет restricted в OpenViking
- **GIVEN** конфигурация `deploy/docker/docker-compose.yml` и клиентские MCP-конфиги в `deploy/docker/configs/`
- **WHEN** проверяется сетевая топология, переменные окружения `agent-host` и попытка передать `restricted`-переписку или несканированные метаданные связей в OpenViking
- **THEN** `agent-host` не имеет `OPENVIKING_API_KEY` и прямого URL `openviking:1933`, `embedding`/`vlm` остаются на `llm-proxy`, а отправка `restricted` или несканированного текста блокируется fail-closed.
