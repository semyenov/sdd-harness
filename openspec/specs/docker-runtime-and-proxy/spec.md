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
