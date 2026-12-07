# Proposal: Волна 1 -- двойная идентичность Principal + Executor, защита L2/L3 ворот и прицельный session-wakeup

## Why

Сейчас в `control-plane` и `ctx` человек и его ИИ-агент неразличимы: агент использует Bearer-токен человека без указания, что действие выполнено агентом и какой именно сессией. Из-за этого:
- в `/inbox`, `/t/{id}`, `/p/{id}` и `/proposals` коллеги не видят, написал ли сообщение/страницу/предложение живой участник или его агент (`agy`, `codex`, `pigo`, `mcp`);
- в `audit_events` при создании/закрытии страниц и предложений пишется заглушка `AgentKind: "api"` вместо реального `agent_kind` и `session_id`;
- L2/L3 API-эндпоинты утверждения предложений и спецификаций проверяют только `RoleAdmin`, не отклоняя вызовы с `executor=agent`;
- при параллельном запуске нескольких агентов одного человека (`dev-1`) ответ на `/p/{id}` не адресуется конкретной сессии агента, а последовательные номера миграций Goose (`00014`, `00015`) создают коллизии при параллельном слиянии веток.

## What Changes

1. **Контракт двойной идентичности (`Principal` + `Executor`) в `contracts`, `ctxclient` и `control-plane`:**
   - В `internal/contracts` добавляются константы `ExecutorHuman`/`ExecutorAgent`/`ExecutorSystem` и структура `ExecutorIdentity` (`kind`, `agent_kind`, `session_id`).
   - Новый модуль `internal/api/identity.go` вычисляет `ExecutorIdentity` в middleware на каждом запросе: cookie-сессия `sdd_session` всегда `human` (`agent_kind="web"`, `session_id=sess.ID`), `/mcp` всегда `agent`, а Bearer-токен с `X-Executor-Kind: agent` или непустым `X-Agent-Kind` -- `agent` (fail-closed при конфликте `X-Executor-Kind: human` + непустой `X-Agent-Kind`), иначе `human` (`agent_kind="cli"`).
   - `ctxclient.Client` отправляет `X-Executor-Kind`, `X-Agent-Kind`, `X-Agent-Session`; `cmd/ctx` определяет `ctx agent ...` по распарсенной команде Kong и проверяет taint-переменную `SDD_AGENT_KIND`, автоматически подхватывая `session_id` из `SDD_SESSION_ID` или `.ctx/session.json`; `prepareAgentEnvironment` и `WriteWorktreeMCP` в `internal/ctxclient/chat.go` проставляют `SDD_AGENT_KIND` и MCP-заголовки агента.
2. **Параллельно-безопасные миграции и хранение идентичности в БД:**
   - `internal/store/migrations.go` включает `goose.WithAllowMissing()`, а новая миграция использует timestamp-версию `20261207180000_actor_executor_identity.sql` (с безопасным `Down`), чтобы будущие параллельные волны могли создавать и сливать миграции в любом порядке без коллизий.
   - Добавляются колонки `created_by_kind`, `created_by_agent`, `created_by_session` в `action_pages`; `author_agent`, `author_session` в `task_messages`; `author_kind`, `author_agent` в `proposals`; синхронизируется `internal/store/schema/schema.sql`.
3. **Серверная защита L2/L3 ворот от `executor=agent` и честный аудит:**
   - `POST /api/v1/proposals/{id}/approve`, `POST /api/v1/proposals/{id}/reject`, `POST /api/v1/specs/{slug}/approve` и `POST /p/{id}/respond` отклоняют запросы с `executor.Kind == "agent"` кодом `403 Forbidden`.
   - `audit_events` в `action_pages`, `task_mail`, `proposals` и `specs` записывают реальные `agent_kind` и `session_id` вместо `"api"`.
4. **Бейджи идентичности в Go SSR UI и прицельный session-wakeup в `harnessd`:**
   - `/inbox`, `/t/{id}`, `/p/{id}` и `/proposals` резолвят отображаемые имена акторов и показывают явные русские бейджи (`Участник`, `Агент · agy`, `Агент · codex`, `Система`) вместо сырых ID.
   - Событие `action_page.responded` передает метаданные `created_by_session` и `created_by_agent`; `harnessd` (`FindWakeTargets` и `BroadcastNoticeForActors`) при наличии `target_session_id` будит и уведомляет строго совпадающую сессию агента, поддерживая параллельную работу нескольких агентов одного участника.

## Boundaries & Constraints

- **Always:**
  - Чистый Go (`go 1.26+`), Huma v2, `pgx/v5`, `sqlc`, `goose/v3`, встроенные Go `html/template`.
  - Вся санитизация заголовков `X-Agent-Kind` и `X-Agent-Session` строгая (allowlist символов и ограничение длины), без попадания сырых секретов, PII или неэкранированного HTML в БД, SSE, аудит или шаблоны.
  - Канонический `ActionPage.ComputeContentSHA256()` и `TaskMessage` SHA для ранее созданных записей без агентских полей сохраняют обратную совместимость.
  - Командные `ctx approve` / `ctx reject` человека в обычном терминале (без `SDD_AGENT_KIND` и вне `ctx agent`) продолжают работать без поломки.
  - Ретрансляция криптографически подписанного Ed25519 решения через `POST /api/v1/tasks/{id}/workflow/decision` и `/workflow/decision/confirm` (`ctx agent team-task decision`) сохраняется без регрессии, поскольку проверяет подпись ключа ревьюера.
  - Модульная организация: логика идентичности выделяется в отдельный файл `internal/api/identity.go`, минимизируя правки в `internal/api/server.go`.
- **Ask First:**
  - Введение отдельных криптографических агентских токенов в таблице `actors` или отключение Bearer-аутентификации для человеческого `ctx approve` (это отдельный breaking change вне Волны 1).
- **Never:**
  - Не логировать сырые Bearer-токены, cookie, секреты или тексты сообщений в `audit_events` и SSE.
  - Не ломать stdlib-only изоляцию `cmd/harness-hook`.
  - Не позволять заголовкам `X-Agent-Kind` / `X-Executor-Kind` переопределять `executor=human` для валидной cookie-сессии `sdd_session` или маскировать `agent` как `human` при непустом `X-Agent-Kind`.

## Non-Goals

- Таблица `agent_leases`, lock на worktree и панель живых агентов (Волна 2).
- Уровни `gate_level` (`L0..L3`), co-editing и `annotations[]` (Волна 3).
- Протокол `handoff`/`consult`/`draft_answer` и CLI `MAINTAINERS` (Волна 4).
- Отдельные агентские токены в БД (выделенная криптографическая изоляция raw `curl` без заголовков).
