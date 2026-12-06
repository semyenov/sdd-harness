# Capability: docker-runtime-and-proxy

## Requirements

### Requirement: Стек Docker Compose из пяти сервисов
Проект SHALL поставлять воспроизводимый `deploy/docker/docker-compose.yml`, запускающий пять сервисов в изолированной сети Docker: `postgres` (`pgvector/pgvector:pg17`), `llm-proxy` (`maximhq/bifrost`), `openviking` (`ghcr.io/volcengine/openviking:latest`), `control-plane` (Go/Huma v2) и `agent-host` (dev-контейнер Linux с `pi-go`, `codex`, `agy`, `hc`, `harnessd` и `harness-hook`).

#### Scenario: Стек запускается чисто с прохождением проверок состояния
- **GIVEN** валидный файл `.env`, настроенный на основе `deploy/docker/.env.example`
- **WHEN** оператор запускает `docker compose up -d`
- **THEN** `postgres`, `llm-proxy`, `openviking` и `control-plane` переходят в статус healthy в порядке зависимостей, а `agent-host` подключает `harnessd` к SSE-потоку `control-plane` без ручного вмешательства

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

# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Сборка и поставка Web SPA в контейнере control-plane и Makefile
`deploy/docker/Dockerfile.control-plane` SHALL собирать статический бандл `ui/web/dist` на отдельном этапе сборки (`oven/bun:1-alpine`) и копировать его в финальный образ `control-plane` с настройкой `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`, а `Makefile` SHALL предоставлять цели `web-install`, `web-build`, `web-test` и `web-dev` с включением `web-test` в `make check`, не нарушая stdlib-only инвариант `cmd/harness-hook` и сборку `make build` без предварительной сборки фронтенда.

#### Scenario: Финальный образ control-plane содержит собранный Web UI и сохраняет чистый Go-бинарник
- **GIVEN** исходный код `ui/web/` и `cmd/control-plane/` в репозитории
- **WHEN** выполняется сборка по `deploy/docker/Dockerfile.control-plane` или запуск `make web-build && make check`
- **THEN** `ui/web/dist/index.html` собирается и копируется в `/var/lib/sdd/web` в контейнере, `CONTROL_PLANE_WEB_DIST_DIR` указывает на этот каталог, `make check` прогоняет `go vet`, `go test -race`, `spec-validate`, `opentui-test` и `web-test`, а `go test ./cmd/harness-hook/...` подтверждает отсутствие сторонних зависимостей у хука

# Capability: docker-runtime-and-proxy

## ADDED Requirements

### Requirement: Поставка собранного Web UI в быстрых и локальных Docker-образах control-plane
`deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local` SHALL упаковывать предварительно собранный статический бандл `web` (подготовленный из `ui/web/dist` в `.runtime/linux-bin/web`) в `/var/lib/sdd/web` и устанавливать `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web`. `Makefile` SHALL предоставлять цель `web-stage-fast` и выполнять ее перед `reload-cp`, `up-full-fast` и `up-local`, чтобы пересборка быстрого или локального контейнера `control-plane` сохраняла работоспособность командного Web UI.

#### Scenario: Быстрая пересборка control-plane сохраняет Web UI и открывает index.html
- **GIVEN** собранный Linux-бинарник `.runtime/linux-bin/control-plane` и актуальный бандл `ui/web/dist`
- **WHEN** выполняется `make web-stage-fast` и сборка по `deploy/docker/Dockerfile.control-plane.fast` или `deploy/docker/Dockerfile.control-plane.local`
- **THEN** `.runtime/linux-bin/web/index.html` копируется в образ по пути `/var/lib/sdd/web`, переменная `CONTROL_PLANE_WEB_DIST_DIR=/var/lib/sdd/web` задана в образе, и `control-plane` продолжает отдавать Web SPA без потери UI после `make reload-cp`, `make up-full-fast` или `make up-local`

# Capability: docker-runtime-and-proxy

## REMOVED Requirements

### Requirement: Сборка Web SPA (ui/web) внутри Dockerfile control-plane и целей Makefile web-*
`deploy/docker/Dockerfile.control-plane*` and `Makefile` SHALL no longer include the `oven/bun:1-alpine` `web-builder` stage, `/var/lib/sdd/web`, `CONTROL_PLANE_WEB_DIST_DIR`, or `web-install`/`web-build`/`web-test`/`web-dev`/`web-stage-fast` targets because browser action and review pages are rendered in pure Go directly inside `control-plane`.

#### Scenario: Чистая Go-сборка образа control-plane без Node/Bun
- **GIVEN** обновленные `deploy/docker/Dockerfile.control-plane*` и `Makefile`
- **WHEN** разработчик запускает `make check` или `make build-linux`
- **THEN** сборка и проверки выполняются без стадии `web-builder`, без копирования `/var/lib/sdd/web` и без `CONTROL_PLANE_WEB_DIST_DIR`.
