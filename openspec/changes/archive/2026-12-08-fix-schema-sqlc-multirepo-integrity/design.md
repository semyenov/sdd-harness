# Design: fix-schema-sqlc-multirepo-integrity

## Architecture

Изменение ограничено пакетом `internal/store` (слой миграций PostgreSQL, каталог `sqlc` и реализации `MemoryStore`/`PGStore`) и не затрагивает HTTP-роуты, CLI-команды или OpenViking.

### 1. Новая миграция `goose` (`20261209020000_schema_integrity_wave1.sql`)
- **`materials` (`NULLS NOT DISTINCT`):**
  - Перед созданием ограничения выполняется безопасная дедупликация строк с `source_id IS NULL` и совпадающим `external_key` (оставляется самая свежая запись по `updated_at DESC, revision DESC, id DESC`, ссылки в `specs.source_material_id` и `proposals.published_material_id` перенаправляются на оставленную запись, чтобы не терять связи).
  - Старое ограничение `materials_source_id_external_key_key` удаляется и заменяется на `CONSTRAINT materials_source_id_external_key_key UNIQUE NULLS NOT DISTINCT (source_id, external_key)` (поддерживается в PostgreSQL 15+, целевая версия проекта -- PostgreSQL 17).
- **`task_repositories` (единственный `primary` на задачу):**
  - Перед созданием индекса лишние строки с `role = 'primary'` для одной и той же `task_id` (кроме первой по `created_at ASC, repo_id ASC`) переводятся в `role = 'affected'`.
  - Создается `CREATE UNIQUE INDEX IF NOT EXISTS idx_task_repositories_primary ON task_repositories (task_id) WHERE role = 'primary'`.
- **`-- +goose Down`:** удаляет `idx_task_repositories_primary` и возвращает стандартный `UNIQUE (source_id, external_key)`.

### 2. Синхронизация `schema.sql` и `queries/specs.sql` + `dbgen`
- `internal/store/schema/schema.sql` приводится к точному соответствию итоговому состоянию всех миграций `goose` до `20261209020000_schema_integrity_wave1.sql` включительно:
  - восстанавливаются все `CHECK`-ограничения и `search_vec TSVECTOR GENERATED ALWAYS AS (...) STORED`;
  - добавляются колонки `material_versions.{abstract_l0, overview_l1, tier_synced_at}`;
  - добавляются статусы `'pending_delete'`, `'deleted'` в `uri_ownership` и `publication_intents`;
  - добавляются таблицы `repositories`, `repo_dependencies`, `task_repositories` (+ `idx_task_repositories_primary`), а также `repo_name` / `spec_kind` и обновленные `UNIQUE`/`PK`/индексы на `specs`, `action_pages`, `proposals`, `capability_maintainers`.
- В `internal/store/queries/specs.sql` все запросы (`GetSpecIdentity`, `InsertSpec`, `UpdateSpec`, `GetSpecBySlug`, `ListSpecs`, `ApproveSpec`) переводятся на работу с парой `(repo_name, slug)` и колонкой `spec_kind`; синхронно обновляются `internal/store/dbgen/specs.sql.go` и `internal/store/dbgen/models.go`.

### 3. Инвариант `SetTaskRepositories`
- В `MemoryStore.SetTaskRepositories` и `PGStore.SetTaskRepositories` выполняется предварительная валидация входного списка после дедупликации по `repo_id`: если после нормализации ролей найдено более одного репозитория с `role == "primary"`, метод возвращает `ErrConflict` до изменения состояния.
- В `PGStore.SetTaskRepositories` нарушение `idx_task_repositories_primary` (SQLSTATE `23505`) дополнительно транслируется в `ErrConflict`.

## Code Map

- `internal/store/migrations/20261209020000_schema_integrity_wave1.sql` -- новая обратимая миграция (`materials` `NULLS NOT DISTINCT` + `idx_task_repositories_primary`).
- `internal/store/schema/schema.sql` -- синхронизированный каталог `sqlc`, полностью отражающий актуальные таблицы, колонки, `CHECK`, `UNIQUE` и индексы.
- `internal/store/queries/specs.sql` -- multi-repo запросы `specs` по `(repo_name, slug)`.
- `internal/store/dbgen/specs.sql.go`, `internal/store/dbgen/models.go` -- синхронизированный код `dbgen`.
- `internal/store/multirepo_memory.go`, `internal/store/multirepo_postgres.go` -- проверка единственности роли `primary` и маппинг `ErrConflict` в `SetTaskRepositories`.
- `internal/store/schema_sync_test.go`, `internal/store/multirepo_test.go` -- fitness-тесты соответствия `migrations == schema.sql`, аудит `specs.sql` и unit/PG-тесты инвариантов `materials` и `task_repositories`.

## Spec Change Log

<!-- Append-only: заполняется при инженерных уточнениях в ходе реализации -->

## Review Triage Log

- **2026-12-09 (Pass 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=0`, `patch=3 (high=1, low=2)`, `defer=1 (low=1)`, `reject=1`.
  - `addressed_findings`:
    1. `[patch/high, blind+edge]` `internal/store/migrations/20261209020000_schema_integrity_wave1.sql` -- перед удалением дубликатов `materials` добавлено перенаправление `uri_ownership.material_id`, `publication_intents.material_id` и перенос `task_material_pins` на `keep_id` (`ON CONFLICT DO NOTHING`), чтобы `ON DELETE CASCADE` не затирал подтвержденное состояние публикации в OpenViking.
    2. `[patch/low, blind+edge]` `internal/store/multirepo_memory.go` -- выровнен приоритет ошибок в `SetTaskRepositories` с `PGStore` (проверка `primaryCount > 1` -> `ErrConflict` до проверки наличия `repo_id` -> `ErrNotFound`).
    3. `[patch/low, blind+edge]` `internal/store/schema_sync_test.go` -- добавлена очистка `defer` для PG-записей, удаление `--`-комментариев перед парсингом DDL и `\bWHERE\s+` в проверке `specs.sql`.
  - `deferred_findings`:
    1. `[defer/low, blind+edge]` `internal/store/dbgen/models.go:90-119` -- неиспользуемые `dbgen`-модели (`MaterialVersion`, `Proposal` и ~20 таблиц без `sqlc`-запросов) требуют полной перегенерации через `sqlc generate` в отдельной инфраструктурной задаче.

## Verification Strategy

1. Unit-тесты без внешней БД (`go test ./internal/store/...`):
   - `TestSchemaSQLMatchesMigrationsCatalog`: парсит все `CREATE TABLE` из `internal/store/migrations/*.sql` и проверяет их наличие в `internal/store/schema/schema.sql`, а также наличие ключевых колонок/ограничений из последних миграций (`NULLS NOT DISTINCT`, `idx_task_repositories_primary`, `abstract_l0`, `pending_delete`, `repositories`, `repo_dependencies`, `task_repositories`).
   - `TestSpecsSQLQueriesScopedByRepoName`: проверяет, что каждый запрос в `internal/store/queries/specs.sql` к таблице `specs` с условием по `slug` обязательно фильтрует и по `repo_name`.
   - `TestSetTaskRepositoriesRejectsMultiplePrimary`: проверяет возврат `ErrConflict` в `MemoryStore` (и в `PGStore` при наличии DSN).
2. Интеграционные тесты PostgreSQL (при заданном `SDD_TEST_POSTGRES_DSN`):
   - прогон `RunMigrations` и сравнение списка таблиц в `information_schema.tables` (кроме `goose_db_version` и `river_*`) со списком таблиц в `schema.sql`;
   - попытка вставить дубль в `materials` с `source_id IS NULL` и одинаковым `external_key` -> ошибка уникальности `23505`;
   - попытка назначить два `primary`-репозитория одной задаче -> `ErrConflict`.
3. Полный прогон проверок репозитория через `ctx agent check --dir <wt>`.
