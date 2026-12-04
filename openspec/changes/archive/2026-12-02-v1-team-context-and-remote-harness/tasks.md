# Задачи: v1 Team Context Hub и Remote SDD Harness

## Фаза 0: Спайки проверки контрактов

- [x] **0.1 Проверить контракт хуков `dimetron/pi-go`**
  - Проверено непосредственно по `dimetron/pi-go/internal/extension/hooks.go`: хуки инструментов используют `{"tool","data"}` (`before_tool`/`after_tool`), хуки жизненного цикла используют `{"event","data"}` (`turn_complete`/`user_input_required`), а upstream сейчас трактует ненулевые коды выхода как нефатальные (`log and continue`). Точные полезные нагрузки и требование MIT-патча принуждения зафиксированы в `design.md`.
- [x] **0.2 Проверить маршрутизацию `maximhq/bifrost` с `codex` и OpenViking**
  - Подтверждено, что Bifrost предоставляет `/v1/responses` и `/openai/v1/responses` с известными пограничными случаями на `configuration_update` / метаданных субагентов Codex (`#8616`, `#4608`). Bifrost зафиксирован как Go-прокси по умолчанию с резервным профилем LiteLLM в `design.md`.

## Фаза 1: Go-модуль, хранилище и базовые примитивы Harness

- [x] **1.1 Инициализировать Go-модуль и тесты архитектурных ограничений**
  - Созданы `go.mod` (`go 1.26`), `sqlc.yaml` и `cmd/harness-hook/stdlib_guard_test.go`, проверяющий импорты исключительно из stdlib в `cmd/harness-hook`.
- [x] **1.2 Схема PostgreSQL 17, миграции и репозиторий `pgx/v5`**
  - Написаны SQL-миграции `goose/v3` (`00001_initial.sql`) с русским `tsvector`, `pg_trgm`, `pgvector`, триггером `LISTEN/NOTIFY`, миграциями River (`rivermigrate`), `PGStore` и `MemoryStore`.
- [x] **1.3 Сканер секретов, редактор PII и движок SDD-политик `cel-go`**
  - Реализованы `internal/harness/redact.go` (`gitleaks/v8/detect` + российские PII) и `internal/harness/policy.go` (`cel.dev/cel-go` + `filepath.EvalSymlinks` + правила `spec`/`implement`/`review`).
- [x] **1.4 Материализатор `.context/` в worktree, SHA-256 записи файлов и шлюз `Stop`**
  - Реализованы `.context/{brief.md,spec.md,materials/}` с разбиением по `## ` через `goldmark` и `.git/info/exclude`, фиксация SHA-256 с `O_NOFOLLOW` и шлюз Stop по `.harness/checks.json` с автоматическим выключателем и `admission.json`.
- [x] **1.5 Адаптеры протокола хуков (`pigo`, `codex`, `agy`) и `cmd/harness-hook`**
  - Реализованы адаптеры только на stdlib (`internal/adapters/{pigo,codex,agy}`) и `cmd/harness-hook` (статический бинарник 3.8 MB на stdlib).

## Фаза 2: Control Plane, источники, OpenViking и MCP

- [x] **2.1 Коннекторы источников Confluence Data Center и Git**
  - Реализованы `internal/sources/git` и `internal/sources/confluence` (PAT/Basic, пользовательский CA bundle, `body.view` -> Markdown через `html-to-markdown/v2`, сохранение снимка при сбоях).
- [x] **2.2 Go-клиент OpenViking и воркеры синхронизации River**
  - Реализованы публикатор `internal/openviking` и `internal/jobs/sync_worker.go` (уникальные периодические задачи `riverqueue/river`).
- [x] **2.3 REST API на Huma v2, RBAC, постоянный SSE и Streamable HTTP MCP**
  - Реализованы `cmd/control-plane`, `internal/api/server.go` (Huma v2 OpenAPI 3.1 + RBAC + `huma/v2/sse` воспроизведение по `Last-Event-ID` + `LISTEN/NOTIFY`) и `internal/mcp/server.go` (`/mcp`).

## Фаза 3: Удаленный демон, CLI и стек Docker Compose

- [x] **3.1 Демон `cmd/harnessd` и CLI `cmd/ctx`**
  - Реализованы `cmd/harnessd`, `internal/harness/daemon.go`, `cmd/ctx` (`kong`) и живой тест распространения дрейфа по SSE для 2 разработчиков.
- [x] **3.2 Пятисервисный стек Docker Compose и патч `pi-go`**
  - Подготовлены `deploy/docker/docker-compose.yml`, `Dockerfile.control-plane`, `Dockerfile.agent-host`, `patches/pigo-enforcing-hooks.patch` (проверен `git apply --check`), `bifrost.json`, `openviking.conf.template` и преднастроенные конфигурации хуков/MCP.
- [ ] **3.3 Живой smoke-тест Docker-стека (`docker compose up -d` + реальная миграция Postgres 17 и smoke-тест OpenViking)**
  - Запустить на живом Docker-демоне с ключами в `.env`, когда потребуется проверить сквозной запуск контейнеров.
