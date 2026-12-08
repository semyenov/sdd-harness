# Capability: docker-runtime-and-proxy

## Requirements

### Requirement: Стек Docker Compose из пяти сервисов
Локальная и серверная Docker-топология (`deploy/docker/docker-compose.yml`) SHALL включать пять сервисов: `postgres` (стандартный образ `${POSTGRES_IMAGE:-postgres:17}` без неиспользуемого расширения `pgvector`), `llm-proxy` (Bifrost), `openviking`, `control-plane` и `agent-host`, сохраняя изоляцию сети агентов, единственный шлюз `control-plane` для записи в OpenViking и совместимость с ранее примененными миграциями Goose.

#### Scenario: Стек из пяти сервисов запускается на стандартном PostgreSQL 17
- **GIVEN** `deploy/docker/docker-compose.yml` настроен на `${POSTGRES_IMAGE:-postgres:17}` для сервиса `postgres`
- **WHEN** запускаются сервисы и применяются миграции `00001`--`00013`
- **THEN** `control-plane` стартует и проходит все миграции без требования установленного расширения `pgvector`, сохраняя изоляцию сети агентов и единственный шлюз OpenViking.

### Requirement: Виртуальные ключи и бюджеты единого LLM-прокси
`llm-proxy` (`maximhq/bifrost`, использующий собственную базу данных внутри `postgres`) SHALL терминировать OpenAI-совместимый трафик от `pi-go`, `codex` и `openviking` (эндпоинты `embedding` и `vlm`) с использованием виртуальных ключей с настраиваемыми лимитами расходов и частоты запросов, не допуская попадания API-ключей вышестоящих провайдеров в `agent-host`.

#### Scenario: Контейнер агента хранит только виртуальный ключ прокси
- **GIVEN** контейнер `agent-host` запущен через Docker Compose
- **WHEN** проверяются переменные окружения и конфигурационные файлы внутри `agent-host`
- **THEN** основные API-ключи вышестоящих провайдеров OpenAI, Anthropic или Gemini отсутствуют; `pi-go` и `codex` используют `http://llm-proxy:4000/v1` с ограниченным виртуальным ключом

#### Scenario: Индексация OpenViking маршрутизируется через llm-proxy
- **GIVEN** сервис `openviking` настроен через `openviking.conf.template`
- **WHEN** `control-plane` отправляет новый документ в `viking://resources/`
- **THEN** вызовы `embedding` и `vlm` из OpenViking маршрутизируются через `http://llm-proxy:4000/v1` и учитываются в бюджете виртуального ключа OpenViking

### Requirement: Преднастроенные системные хуки и конфигурации MCP в контейнере агента
`Dockerfile.agent-host` SHALL предустанавливать `harness-hook`, `harnessd`, `ctx`, `pi-go` и `herdr-core` (`hc`), а также преднастраивать системные/глобальные хуки и конфигурации Streamable HTTP MCP для `pi-go`, `codex` (`/etc/codex/hooks.json` и `config.toml`) и `agy` (`~/.gemini/config/hooks.json` и `mcp_config.json`).

#### Scenario: Новый worktree автоматически наследует SDD-хуки
- **GIVEN** оператор создает новый `git worktree` внутри `agent-host` с помощью `ctx worktree prepare`
- **WHEN** внутри этого worktree запускается `pi-go`, `codex` или `agy`
- **THEN** все хуки жизненного цикла маршрутизируются через `harness-hook` -> `/run/harness/harnessd.sock`, а оба MCP-эндпоинта (`openviking:1933/mcp` и `control-plane:8080/mcp`) обнаруживаются немедленно без ручной настройки доверия хукам для каждого репозитория

### Requirement: Согласованное постоянное хранение и проверка восстановления
Все stateful-тома (`postgres_data`, `openviking_data`, `worktrees_data`) MUST быть явно смонтированы как именованные тома Docker, а `control-plane` MUST уметь пересобирать проекции OpenViking `viking://resources/` из таблиц PostgreSQL `blobs` + `materials` после потери тома.

#### Scenario: Проекция OpenViking пересобирается из авторитетного состояния Postgres
- **GIVEN** синхронизированные данные Git, Confluence и утвержденные командные решения сохранены в PostgreSQL 17
- **WHEN** том `openviking_data` очищается и выполняется `ctx sync --republish-openviking`
- **THEN** все активные материалы зон `confirmed` и `team` повторно публикуются по своим каноническим URI `viking://resources/` с совпадающими контрольными суммами SHA-256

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

### Requirement: Совместимость TargetURI в openviking.Find и доступность ollama в сети cp-internal
When `control-plane` queries `openviking.Find`, it SHALL pass `TargetURI: "viking://resources"` (without a trailing slash) so OpenViking accepts the search request with `200 OK`, and in `deploy/docker/docker-compose.fast.yml` the `ollama` service SHALL be attached to `cp-internal` so the isolated `openviking` container can reach `http://ollama:11434/v1` without exposing `openviking` to `agent-host`.

#### Scenario: Поиск openviking.Find использует нормализованный target_uri и ollama доступен из cp-internal
- **GIVEN** `control-plane` вызывает `openviking.Find` и используется `deploy/docker/docker-compose.fast.yml`
- **WHEN** отправляется `POST /api/v1/search/find` и проверяется конфигурация сетей Docker
- **THEN** в JSON-теле `Find` передается `"target_uri": "viking://resources"` без завершающего слэша, а сервис `ollama` подключен к `cp-internal`.

### Requirement: Локальные эмбеддинги OpenViking через хостовый Ollama с сохранением изоляции от agent-host
В локальной конфигурации fast-стека (`deploy/docker/docker-compose.fast.yml` и `deploy/docker/openviking.codex.conf`) `openviking` SHALL обращаться к нативному хостовому `ollama` через `http://host.docker.internal:11434/v1` (с `extra_hosts: ["host.docker.internal:host-gateway"]` и выделенной egress-сетью `ov-egress`), не подключаясь к сети `sdd-net`, чтобы сохранить полную сетевую изоляцию от `agent-host`.

#### Scenario: Fast-стек маршрутизирует эмбеддинги OpenViking на хостовый Ollama без доступа из agent-host
- **GIVEN** конфигурация локального fast-стека в `deploy/docker/docker-compose.fast.yml` и `deploy/docker/openviking.codex.conf`
- **WHEN** проверяется топология сетей и конфигурация эмбеддингов
- **THEN** `openviking.codex.conf` указывает `http://host.docker.internal:11434/v1`, `docker-compose.fast.yml` настраивает `host.docker.internal:host-gateway` и сети `cp-internal` + `ov-egress` для `openviking`, и `openviking` не подключен к `sdd-net`
