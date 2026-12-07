# Delta: team-context-hub

## ADDED Requirements

### Requirement: Разделение Principal и Executor в middleware, proposals и запрет подписания L2/L3 решений агентом
`control-plane` SHALL resolve a strict `ExecutorIdentity` (`human`, `agent`, `system`) alongside the authenticated `Principal` on every API and `/mcp` request, SHALL treat `/mcp` and any Bearer request with `X-Executor-Kind: agent` or non-empty `X-Agent-Kind` (fail-closed even when `X-Executor-Kind: human` conflicts with a non-empty `X-Agent-Kind`) as `executor=agent`, SHALL persist `author_kind` and `author_agent` on `proposals`, and SHALL reject `executor=agent` calls to `POST /api/v1/proposals/{id}/approve`, `POST /api/v1/proposals/{id}/reject`, and `POST /api/v1/specs/{slug}/approve` with `403 Forbidden` while allowing human `admin` calls via cookie session or non-agent CLI.

#### Scenario: Агент с токеном администратора получает 403 при попытке утвердить proposal или spec
- **GIVEN** `pending` предложение `P1` и черновик спецификации `S1`, а запрос выполняется по Bearer-токену `admin` с заголовком `X-Executor-Kind: agent` или `X-Agent-Kind: codex` (включая конфликтный заголовок `X-Executor-Kind: human` при `X-Agent-Kind: codex`)
- **WHEN** вызываются `POST /api/v1/proposals/P1/approve`, `POST /api/v1/proposals/P1/reject` или `POST /api/v1/specs/S1/approve`
- **THEN** `control-plane` возвращает `403 Forbidden` без изменения состояния `P1` и `S1`, тогда как вызов `admin` без агентских заголовков (или через cookie-сессию) с точным SHA-256 выполняется успешно.

#### Scenario: Предложение от агента через API или MCP сохраняет author_kind и author_agent и отображается в /proposals
- **GIVEN** агент вызывает `POST /api/v1/proposals` с `X-Agent-Kind: agy` или MCP-инструмент `sdd_propose_note`
- **WHEN** администратор открывает `GET /proposals` или `GET /api/v1/proposals`
- **THEN** предложение хранит `author_kind=agent` и `author_agent` (`agy` или `mcp`), а `/proposals` отображает имя автора с бейджем агента.

### Requirement: Параллельно-безопасные миграции базы данных Goose с поддержкой несмежных версий
`store.RunMigrations` SHALL invoke Goose with `goose.WithAllowMissing()` so that timestamp-versioned migrations (`YYYYMMDDHHMMSS_<slug>.sql`) authored on parallel branches can be merged and applied in any order without sequential numbering collisions, while keeping all existing `00001`--`00013` migrations intact.

#### Scenario: Применение timestamp-миграции поверх 00001--00013 с goose.WithAllowMissing
- **GIVEN** база данных PostgreSQL 17 со схемой `00001`--`00013` и новая миграция `20261207180000_actor_executor_identity.sql`
- **WHEN** вызывается `store.RunMigrations`
- **THEN** все миграции применяются успешно без ошибки `missing migration`, колонки идентичности доступны в `action_pages`, `task_messages` и `proposals`, а откат `Down` корректно удаляет добавленные колонки.
