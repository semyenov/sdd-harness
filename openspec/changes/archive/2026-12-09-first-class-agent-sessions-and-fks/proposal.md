# Proposal: first-class-agent-sessions-and-fks

## Why

Волна 2 нормализации модели данных `sdd-harness` (архитектурное предложение `73f29d86-1356-4786-aba3-516058157662`) устраняет два ключевых структурных пробела уровня P1 в PostgreSQL:
1. В схеме отсутствует первоклассная сущность `agent_sessions`: `session_id` хранится как невалидируемая строка в `agent_leases`, `task_messages`, `action_pages`, `task_handoffs`, `audit_events` и `admissions`, хотя адресация и пробуждение сессий агентов уже используются в системе.
2. Шесть ссылочных колонок хранят опциональные связи как пустые строки `TEXT NOT NULL DEFAULT ''` либо без `FOREIGN KEY` (`action_pages.recipient_actor_id`, `action_pages.closed_by`, `task_messages.recipient_actor_id`, `materials.current_version_id`, `publication_intents.material_version_id`, `publication_intents.blob_sha256`), из-за чего БД не защищает от висячих ссылок.

## What Changes

- Добавить обратимую миграцию `goose` в `internal/store/migrations/`:
  - создать таблицу `agent_sessions (id, actor_id FK, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at)` и бэкфиллить в нее существующие записи из `agent_leases`;
  - добавить FK `agent_leases.session_id -> agent_sessions(id) ON DELETE CASCADE`;
  - перевести `action_pages.recipient_actor_id`, `action_pages.closed_by`, `task_messages.recipient_actor_id` в nullable `TEXT NULL REFERENCES actors(id) ON DELETE SET NULL` (с безопасной очисткой пустых/сиротских значений и обновлением частичных индексов на `IS NOT NULL`);
  - добавить `DEFERRABLE INITIALLY DEFERRED` FK `materials.current_version_id -> material_versions(id) ON DELETE SET NULL`, а также FK `publication_intents.material_version_id -> material_versions(id) ON DELETE CASCADE` и `publication_intents.blob_sha256 -> blobs(sha256)` (с безопасной очисткой сирот перед добавлением ограничений).
- Добавить контракт `AgentSession` и `AgentSessionRepository` (`UpsertAgentSession`, `GetAgentSession`, `ListAgentSessions`, `EndAgentSession`) в `internal/store/` с реализациями в `MemoryStore` и `PGStore`.
- Связать `AcquireOrHeartbeatAgentLease` и `ReleaseAgentLease` с автоматическим обновлением `agent_sessions` в обоих бэкендах.
- Обновить SQL-запросы в `action_pages_postgres.go` и `task_mail_postgres.go` на работу с `NULLIF(..., '')` / `COALESCE(..., '')` при полном сохранении Go-структур и HTTP/CLI-контрактов.
- Синхронизировать `internal/store/schema/schema.sql` и добавить unit- и PG-интеграционные тесты (`internal/store/agent_sessions_test.go`, обновление `schema_sync_test.go`).

## Boundaries & Constraints

- **Always:**
  - Сохранять 100% обратную совместимость существующих HTTP API, CLI и Go-структур (`RecipientActorID`, `ClosedBy` остаются `string`, где `""` соответствует `NULL` в БД).
  - Делать миграцию безопасной для уже существующих данных (бэкфилл `agent_sessions` до добавления FK, обнуление сиротских значений, обратимый `-- +goose Down`).
  - Проверять оба бэкенда (`MemoryStore` и `PGStore`) одинаковыми тестами поведения `AgentSessionRepository` и `AgentLeaseRepository`.
- **Ask First:**
  - Если потребуется ломать или удалять существующие поля `action_pages.parent_message_id` / `task_messages.action_page_id` (используются в ACL и handoff-тестах) или переименовывать `repo_name` в `repo_id` во внешних API.
- **Never:**
  - Не переносить в эту ветку задачи Волн 3-4 (декомпозиция `task_workflows.record`, партиционирование `audit_events`).
  - Не редактировать исторические файлы миграций в `internal/store/migrations/`.

## Non-Goals

- Удаление двусторонней связи `action_pages.parent_message_id` / `task_messages.action_page_id` (требует согласования контракта ACL/handoff).
- Переименование `repo_name` -> `repo_id` и обязательный FK на `repositories(repo_id)` для legacy `repo_name = ''`.
- Декомпозиция `task_workflows.record` JSONB (Волна 3) и партиционирование `audit_events` (Волна 4).
