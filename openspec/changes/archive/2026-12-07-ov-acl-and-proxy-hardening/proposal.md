# Proposal: Изоляция agent-host от OpenViking, серверная подстановка ACL-идентичности и fail-closed запреты

## Why

В текущей Docker-конфигурации (`deploy/docker/openviking.conf.template`, `deploy/docker/docker-compose.yml`) OpenViking работает с `auth_mode: "trusted"`, а `agent-host` в той же сети `sdd-net` получает прямой URL `http://openviking:1933/mcp`, что создает риск обхода единого governance-слоя `control-plane`. Кроме того, `internal/openviking/client.go` всегда отправляет `X-OpenViking-Role: admin`, не разделяя пользовательские read-запросы и системную публикацию.

## What Changes

- **Сетевая и ролевая изоляция `agent-host` (`deploy/docker/`):** убрать прямой write/admin-доступ и `root_api_key` из `agent-host`; перевести конфиги агентов (`agy-mcp-config.json`, `codex-config.toml`, `pigo-config.json`) на работу исключительно через `control-plane` MCP/API (сохранив маршрутизацию `embedding`/`vlm` OpenViking через `llm-proxy`).
- **Серверная подстановка `X-OpenViking-*` из `actorFromCtx(ctx)`:** добавить в `internal/openviking` контекстную идентичность (`WithActorIdentity(ctx, account, user, role)`): входящие заголовки `X-OpenViking-*` от клиентов игнорируются/срезаются в HTTP-middleware `control-plane`; для пользовательского чтения/поиска выставляется `User = actor.ID`, `Role = "user"` (fail-closed при `actor == nil || !actor.Active`), а `Role = "admin"` остается только для системного publisher/reconciler.
- **Явный fail-closed запрет опасного контента:** гарантировать, что `task_messages`/`action_pages` с `audience='restricted'`, материалы `private`/`revoked`, неутвержденные `proposals` и сырые промпты/сессии никогда не отправляются в OpenViking; все текстовые метаданные `Relations` (`reason`, теги) сканируются через `Scanner.SanitizeForIngestion` / `scanTextClean` fail-closed.

## Boundaries & Constraints

- **Always:**
  - Единственной точкой записи в `viking://resources/` остается governance-слой `control-plane` (после `Scanner` + SHA-256).
  - OpenViking MUST продолжать маршрутизировать `embedding` и `vlm` через `llm-proxy`.
  - Входящие клиентские заголовки `X-OpenViking-*` MUST полностью игнорироваться и перезаписываться сервером из верифицированного `actorFromCtx`.
- **Ask First:**
  - Включение OpenViking `Sessions` (даже в opt-in режиме per-actor).
  - Изменение схемы аутентификации браузерных `sdd_session` cookie.
- **Never:**
  - Не передавать `OPENVIKING_API_KEY` (`root_api_key`) в контейнер `agent-host`.
  - Не отправлять `restricted`-переписку, сырые промпты или `audit_events` в OpenViking.

## Non-Goals

- Базовая миграция на `sdk/go` (Волна 1: `ov-sdk-transport-and-resilience`).
- Очистка `revoked`-проекций (Волна 2) и L0/L1 RRF (Волна 3).
