# Design: first-class-agent-sessions-and-fks

## Architecture

Изменение ограничено пакетом `internal/store` (миграция PostgreSQL, `schema.sql`, `AgentSessionRepository`, обновление `agent_leases_*`, `action_pages_postgres.go`, `task_mail_postgres.go`) и сохраняет полную совместимость со всеми существующими потребителями `store.Store`.

### 1. Таблица `agent_sessions` и жизненный цикл
```sql
CREATE TABLE agent_sessions (
    id           TEXT PRIMARY KEY,
    actor_id     TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    agent_kind   TEXT NOT NULL DEFAULT '',
    repo_name    TEXT NOT NULL DEFAULT '',
    worktree_key TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'idle', 'ended')),
    started_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at     TIMESTAMPTZ NULL
);
```
- `id TEXT PRIMARY KEY` (а не `UUID`), чтобы поддерживать любые валидные идентификаторы сессий, проходящие `contracts.SanitizeAgentSession` (UUID, адаптерные ID, тестовые ID).
- В `AcquireOrHeartbeatAgentLease` (и в `PGStore`, и в `MemoryStore`) перед вставкой/обновлением `agent_leases` выполняется upsert в `agent_sessions` со статусом `'active'` (или `'idle'`, если `lease.State == AgentLeaseStateIdle`), обновляя `last_seen_at`, `worktree_key`, `repo_name`, `agent_kind` и очищая `ended_at`.
- В `ReleaseAgentLease` связанная запись `agent_sessions` переводится в статус `'idle'` (если не была уже `'ended'`).
- Явное завершение сессии доступно через `EndAgentSession(ctx, sessionID)` (`status = 'ended'`, `ended_at = NOW()`).

### 2. Реальные nullable FK вместо `''` и закрытие висячих ссылок
- **`action_pages.recipient_actor_id`, `action_pages.closed_by`, `task_messages.recipient_actor_id`:**
  - `ALTER COLUMN ... DROP NOT NULL`, `DROP DEFAULT`, конвертация `''` и несуществующих `actor_id` в `NULL`, затем `ADD CONSTRAINT ... FOREIGN KEY (...) REFERENCES actors(id) ON DELETE SET NULL`.
  - Частичные индексы `idx_action_pages_open_dedup`, `idx_action_pages_recipient_status`, `idx_task_messages_recipient_created` пересоздаются с предикатом `recipient_actor_id IS NOT NULL`.
  - В `action_pages_postgres.go` и `task_mail_postgres.go` запись идет через `NULLIF($n, '')`, чтение -- через `COALESCE(..., '')`.
- **`materials.current_version_id`:**
  - Обнуление возможных сирот (`WHERE current_version_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM material_versions ...)`), затем `ADD CONSTRAINT fk_materials_current_version FOREIGN KEY (current_version_id) REFERENCES material_versions(id) ON DELETE SET NULL DEFERRABLE INITIALLY DEFERRED`.
- **`publication_intents.material_version_id` и `publication_intents.blob_sha256`:**
  - Удаление возможных сиротских интентов без версии/блоба, затем `ADD CONSTRAINT fk_publication_intents_version FOREIGN KEY (material_version_id) REFERENCES material_versions(id) ON DELETE CASCADE` и `ADD CONSTRAINT fk_publication_intents_blob FOREIGN KEY (blob_sha256) REFERENCES blobs(sha256)`.

## Code Map

- `internal/store/migrations/20261209040000_agent_sessions_and_fks.sql` -- обратимая миграция (создание `agent_sessions`, бэкфилл, FK на `agent_leases`, nullable FK на `action_pages`/`task_messages`, FK на `materials`/`publication_intents`).
- `internal/store/schema/schema.sql` -- синхронизация каталога `sqlc` с новой таблицей, FK и обновленными частичными индексами.
- `internal/store/agent_sessions.go`, `internal/store/agent_sessions_memory.go`, `internal/store/agent_sessions_postgres.go` -- модель `AgentSession`, интерфейс `AgentSessionRepository` и реализации.
- `internal/store/interface.go` -- включение `AgentSessionRepository` в `store.Store`.
- `internal/store/agent_leases_memory.go`, `internal/store/agent_leases_postgres.go` -- автоматический upsert/touch `agent_sessions` при `AcquireOrHeartbeatAgentLease` и `ReleaseAgentLease`.
- `internal/store/action_pages_postgres.go`, `internal/store/task_mail_postgres.go` -- переход на `NULLIF(..., '')` и `COALESCE(..., '')` для nullable actor FK.
- `internal/store/agent_sessions_test.go`, `internal/store/schema_sync_test.go` -- unit- и PG-интеграционные тесты.

## Spec Change Log

<!-- Append-only: заполняется при инженерных уточнениях в ходе реализации -->

## Review Triage Log

- **2026-12-09 (Pass 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=6 (high=3, medium=2, low=1)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    1. `[patch/high, blind+edge]` `internal/store/task_mail_postgres.go:310,328` -- квоты `consult` и `mail` переведены на `recipient_actor_id IS NOT DISTINCT FROM NULLIF($2, '')`, чтобы broadcast-сообщения с `NULL` не обходили часовую квоту.
    2. `[patch/high, blind+edge]` `internal/store/agent_leases_postgres.go`, `agent_sessions_postgres.go`, `agent_sessions_memory.go` -- `AcquireOrHeartbeatAgentLease` и `ReleaseAgentLease` обернуты в единую `pgx.Tx` (откат `agent_sessions` при конфликте/запрете/FK), добавлена защита от перехвата чужого `session_id` (`ErrConflict`), учтены мульти-worktree lease при переводе в `idle`, выровнен маппинг `idle`/`released` -> `idle`.
    3. `[patch/high, blind]` `internal/store/action_pages_postgres.go:428`, `internal/store/postgres.go:356`, `internal/store/postgres_reliability.go`, `internal/store/migrations/20261209040000_agent_sessions_and_fks.sql` -- `closed_by` обрабатывает `"system"` как `NULL` и маппит `23503 -> ErrNotFound`; `publication_intents.{material_version_id,blob_sha256}` сделаны nullable для `RevokeMaterial` (`pending_delete` при `current_version_id IS NULL`) с `NULLIF`/`COALESCE`.
    4. `[patch/medium, blind+edge]` `internal/store/migrations/20261209040000_agent_sessions_and_fks.sql` -- добавлена очистка legacy-строк `agent_leases` с `session_id = ''` до добавления FK и исправлен бэкфилл `state IN ('released', 'idle')`.
    5. `[patch/medium, edge]` `internal/store/agent_sessions_test.go` -- добавлены тест на защиту от перехвата `session_id` и PG-тест FK `publication_intents.blob_sha256`.
    6. `[patch/low, blind+edge]` `internal/store/agent_sessions_memory.go`, `agent_sessions_postgres.go` -- клонирование `*time.Time` (`EndedAt`), сохранение исходного `EndedAt` при повторном upsert и использование `s.nowFn` в `PGStore`.

## Verification Strategy

1. Unit-тесты (`go test -race -count=1 ./internal/store/...`):
   - `TestAgentSessionsLifecycleAndLeaseSync` (на `MemoryStore`): проверяет `UpsertAgentSession`, `GetAgentSession`, `ListAgentSessions`, `EndAgentSession`, а также автоматическую регистрацию и обновление `agent_sessions` при `AcquireOrHeartbeatAgentLease` и `ReleaseAgentLease`.
   - `TestSchemaSQLMatchesMigrationsCatalog`: проверяет наличие `agent_sessions` и ключевых FK в `schema.sql`.
2. Интеграционные тесты PostgreSQL (`SDD_TEST_POSTGRES_DSN`):
   - `TestPGStoreAgentSessionsAndFKIntegrity`: проверяет `RunMigrations`, FK `agent_leases.session_id -> agent_sessions(id)`, отклонение несуществующего `recipient_actor_id` в `action_pages` и `task_messages`, отклонение несуществующего `current_version_id` в `materials` и несуществующего `blob_sha256` в `publication_intents`.
3. Полный прогон `go vet ./...` и профильных тестов пакетов `internal/store`, `internal/api`, `internal/harness`.
