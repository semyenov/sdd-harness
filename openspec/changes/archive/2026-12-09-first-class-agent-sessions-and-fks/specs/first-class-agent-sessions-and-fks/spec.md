# Capability: first-class-agent-sessions-and-fks

## ADDED Requirements

### Requirement: Первоклассный реестр `agent_sessions` и синхронизация с `agent_leases`
When агент захватывает или продлевает lease worktree через `AcquireOrHeartbeatAgentLease`, `store` SHALL автоматически регистрировать или обновлять соответствующую запись в `agent_sessions` (связанную с `actors(id)`), а `AgentSessionRepository` SHALL поддерживать явное чтение, фильтрацию и завершение (`EndAgentSession`) сессий в `MemoryStore` и `PGStore`.

#### Scenario: Захват и освобождение lease автоматически поддерживают запись `agent_sessions`
- **GIVEN** зарегистрирован актор `alice`
- **WHEN** вызывается `AcquireOrHeartbeatAgentLease` с `session_id = "sess-1"`, затем `ReleaseAgentLease`, а затем `EndAgentSession("sess-1")`
- **THEN** после захвата `GetAgentSession("sess-1")` возвращает `status = "active"`, после освобождения lease -- `status = "idle"`, а после `EndAgentSession` -- `status = "ended"` с заполненным `ended_at`

### Requirement: Реальные nullable `FOREIGN KEY` для ссылок на акторов в `action_pages` и `task_messages`
When в `action_pages` или `task_messages` записываются опциональные поля `recipient_actor_id` или `closed_by`, PostgreSQL SHALL хранить отсутствие значения как `NULL` и SHALL проверять непустые значения через `FOREIGN KEY REFERENCES actors(id) ON DELETE SET NULL`, сохраняя в Go-слое представление `""` для отсутствующего значения.

#### Scenario: Несуществующий `recipient_actor_id` отклоняется БД, а пустое значение сохраняется как `NULL`
- **GIVEN** в PostgreSQL применены все миграции `goose` и существует актор `alice`
- **WHEN** создается `action_page` с пустым `recipient_actor_id = ""`, а затем выполняется попытка вставить `action_page` с несуществующим `recipient_actor_id = "ghost-actor"`
- **THEN** первая запись сохраняется с `recipient_actor_id IS NULL` и читается в Go как `""`, а вторая отклоняется PostgreSQL с нарушением `FOREIGN KEY` (`23503`)

### Requirement: Ссылочная целостность `materials.current_version_id` и `publication_intents`
When в PostgreSQL обновляется `materials.current_version_id` или создается запись в `publication_intents`, БД SHALL обеспечивать ссылочную целостность через `FOREIGN KEY` на `material_versions(id)` и `blobs(sha256)`.

#### Scenario: Попытка записать несуществующий `current_version_id` или `blob_sha256` отклоняется БД
- **GIVEN** в PostgreSQL существует материал в `materials` и запись в `uri_ownership`
- **WHEN** выполняется попытка установить `materials.current_version_id = "missing-ver"` или вставить `publication_intents` с несуществующим `blob_sha256`
- **THEN** PostgreSQL отклоняет операцию с нарушением `FOREIGN KEY` (`23503`)
