# Proposal: fix-schema-sqlc-multirepo-integrity

## Why

Аудит модели данных `sdd-harness` выявил критические расхождения и пробелы целостности уровня P0 в слое хранения PostgreSQL (`internal/store`):
1. Каталог `internal/store/schema/schema.sql` отстает от последних миграций `goose` (`20261208001000`, `20261208002000`, `20261208020000`) и потерял часть `CHECK`-ограничений и `GENERATED` колонки `search_vec`.
2. Запросы в `internal/store/queries/specs.sql` (и сгенерированный `internal/store/dbgen/specs.sql.go`) по-прежнему фильтруют таблицу `specs` только по `slug`, хотя миграция `20261208020000_multirepo_and_c4.sql` перевела уникальность на `(repo_name, slug)`.
3. Ограничение `UNIQUE (source_id, external_key)` в `materials` не использует `NULLS NOT DISTINCT`, из-за чего PostgreSQL допускает дубли локально опубликованных материалов (`source_id IS NULL`) с одинаковым `external_key`.
4. В `task_repositories` отсутствует частичное ограничение уникальности для роли `primary`, поэтому одной задаче можно назначить несколько `primary`-репозиториев как в БД, так и в `MemoryStore`.

Это Волна 1 из 4-волнового плана нормализации модели данных (архитектурное предложение `73f29d86-1356-4786-aba3-516058157662`).

## What Changes

- Добавить обратимую миграцию `goose` в `internal/store/migrations/`:
  - заменить `UNIQUE (source_id, external_key)` в `materials` на `UNIQUE NULLS NOT DISTINCT (source_id, external_key)` с безопасной дедупликацией существующих строк при `source_id IS NULL`;
  - добавить частичный уникальный индекс `idx_task_repositories_primary` на `task_repositories (task_id) WHERE role = 'primary'` с безопасным понижением дублирующихся `primary`-связей до `affected`.
- Синхронизировать `internal/store/schema/schema.sql` со всеми миграциями `goose` (включая `repositories`, `repo_dependencies`, `task_repositories`, `repo_name`/`spec_kind`, `abstract_l0`/`overview_l1`/`tier_synced_at`, статусы `pending_delete`/`deleted`, `CHECK`-ограничения и `GENERATED ALWAYS AS ... STORED`).
- Обновить `internal/store/queries/specs.sql` и `internal/store/dbgen/specs.sql.go` (и связанные модели `dbgen/models.go`) под составной ключ `(repo_name, slug)`.
- Привести `SetTaskRepositories` в `MemoryStore` и `PGStore` к единому инварианту: передача более одного уникального репозитория с ролью `primary` для одной задачи возвращает `ErrConflict`.
- Добавить автоматизированные fitness- и интеграционные тесты (`internal/store/schema_sync_test.go`), проверяющие соответствие `migrations/*.sql` и `schema.sql`, изоляцию `specs.sql` по `repo_name`, а также DB-инварианты `materials` и `task_repositories`.

## Boundaries & Constraints

- **Always:**
  - Сохранять полную обратную совместимость однорепозиторного режима (`repo_name = ''`).
  - Делать миграцию идемпотентной и обратимой (`-- +goose Up` / `-- +goose Down`) без потери пользовательских данных.
  - Проверять оба бэкенда (`MemoryStore` и `PGStore`) одинаковым контрактом ошибок (`ErrConflict` при множественных `primary`-репозиториях).
- **Ask First:**
  - Если потребуется менять публичный интерфейс `store.Store` или ломать существующие сигнатуры HTTP/CLI API.
  - Если для перегенерации `dbgen` потребуется сетевая загрузка отсутствующей локально утилиты `sqlc` (вместо ручной детерминированной синхронизации или локального `go run`).
- **Never:**
  - Не переносить в это изменение задачи Волн 2-4 (таблица `agent_sessions`, декомпозиция `task_workflows.record`, партиционирование `audit_events`, переименование `repo_name` -> `repo_id`).
  - Не модифицировать уже примененные исторические файлы миграций в `internal/store/migrations/`.

## Non-Goals

- Создание таблицы `agent_sessions` и унификация колонок исполнителя (Волна 2).
- Декомпозиция `task_workflows.record` JSONB и удаление `tasks.pinned_uris_json` / `project_task_keys` (Волна 3).
- Партиционирование `audit_events` и GC-воркеры River (Волна 4).
