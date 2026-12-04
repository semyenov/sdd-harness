# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Пятисервисный стек Docker Compose
Проект SHALL поставлять воспроизводимый `deploy/docker/docker-compose.yml`, запускающий пять сервисов в изолированной сети Docker: `postgres` (`pgvector/pgvector:pg17`), `llm-proxy` (`maximhq/bifrost`), `openviking` (`ghcr.io/volcengine/openviking:latest`), `control-plane` (Go/Huma v2) и `agent-host` (Linux dev-контейнер с `pi-go`, `codex`, `agy`, `hc`, `harnessd` и `harness-hook`).

#### Scenario: Стек чисто запускается с прохождением проверок здоровья
- **GIVEN** валидный файл `.env`, настроенный на основе `deploy/docker/.env.example`
- **WHEN** оператор запускает `docker compose up -d`
- **THEN** `postgres`, `llm-proxy`, `openviking` и `control-plane` переходят в состояние healthy в порядке зависимостей, а `agent-host` подключает `harnessd` к SSE `control-plane` без ручного вмешательства

### Requirement: Единые виртуальные ключи и бюджеты LLM-прокси
`llm-proxy` (`maximhq/bifrost`, использующий собственную базу данных внутри `postgres`) SHALL терминировать OpenAI-совместимый трафик от `pi-go`, `codex` и `openviking` (эндпоинты `embedding` и `vlm`) с помощью виртуальных ключей с настраиваемыми лимитами расходов и частоты запросов, не допуская попадания API-ключей вышестоящих провайдеров в `agent-host`.

#### Scenario: Контейнер агента содержит только виртуальный ключ прокси
- **GIVEN** `agent-host` запущен через Docker Compose
- **WHEN** проверяются переменные окружения и файлы конфигурации внутри `agent-host`
- **THEN** внутри отсутствуют мастер API-ключи OpenAI, Anthropic или Gemini; `pi-go` и `codex` используют `http://llm-proxy:4000/v1` с ограниченным виртуальным ключом

#### Scenario: Индексация OpenViking маршрутизируется через llm-proxy
- **GIVEN** `openviking` настроен через `openviking.conf.template`
- **WHEN** `control-plane` отправляет новый документ в `viking://resources/`
- **THEN** вызовы `embedding` и `vlm` из OpenViking маршрутизируются через `http://llm-proxy:4000/v1` и учитываются в рамках бюджета виртуального ключа OpenViking

### Requirement: Преднастроенные системные хуки и конфигурации MCP в контейнере агента
`Dockerfile.agent-host` SHALL предварительно устанавливать `harness-hook`, `harnessd`, `ctx`, `pi-go` и `herdr-core` (`hc`), а также предварительно подключать системные/глобальные конфигурации хуков и Streamable HTTP MCP для `pi-go`, `codex` (`/etc/codex/hooks.json` и `config.toml`) и `agy` (`~/.gemini/config/hooks.json` и `mcp_config.json`).

#### Scenario: Новый worktree автоматически наследует SDD-хуки
- **GIVEN** оператор создает новый `git worktree` внутри `agent-host` с помощью `ctx worktree prepare`
- **WHEN** запускается `pi-go`, `codex` или `agy` внутри этого worktree
- **THEN** все хуки жизненного цикла маршрутизируются через `harness-hook` -> `/run/harness/harnessd.sock`, а оба MCP-эндпоинта (`openviking:1933/mcp` и `control-plane:8080/mcp`) сразу доступны для обнаружения без ручной настройки доверия хукам для каждого репозитория

### Requirement: Консистентное хранение и проверка восстановления
Все тома с состоянием (`postgres_data`, `openviking_data`, `worktrees_data`) MUST быть явно смонтированы как именованные Docker-тома, а `control-plane` MUST уметь пересобирать проекции OpenViking `viking://resources/` из таблиц PostgreSQL `blobs` + `materials` после потери тома.

#### Scenario: Проекция OpenViking пересобирается из авторитетного состояния Postgres
- **GIVEN** синхронизированные материалы Git, Confluence и утвержденные командные решения, сохраненные в PostgreSQL 17
- **WHEN** том `openviking_data` очищается и выполняется `ctx sync --republish-openviking`
- **THEN** все активные материалы зон `confirmed` и `team` повторно публикуются по своим каноническим URI `viking://resources/` с совпадающими контрольными суммами SHA-256
