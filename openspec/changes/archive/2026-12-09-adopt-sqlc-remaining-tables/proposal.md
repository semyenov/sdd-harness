---
wave: 1
depends_on: []
owned_paths:
  - internal/store/queries/
  - internal/store/dbgen/
  - internal/store/multirepo_postgres.go
  - internal/store/action_pages_postgres.go
  - internal/store/task_mail_postgres.go
---

# Proposal: Перевод оставшихся таблиц PGStore на sqlc (`adopt-sqlc-remaining-tables`)

## Why

После добавления таблиц multi-repo (`repositories`, `repo_dependencies`, `task_repositories`), страниц решений (`action_pages`) и почты/мейнтейнеров задач (`task_messages`, `capability_maintainers`) их запросы в `PGStore` были написаны вручную поверх `pgx` с многоколоночными вызовами `Scan(...)` (до 34 колонок в `action_pages` и 23 колонок в `task_messages`). При этом `internal/store/schema/schema.sql` уже синхронизирован со всеми миграциями `goose` (проверяется `TestSchemaSQLMatchesMigrationsCatalog`), а `sqlc.yaml` настроен на генерацию типизированного кода `internal/store/dbgen/` под `pgx/v5`.

Перевод статических CRUD-, lookup- и транзакционных SQL-запросов этих таблиц в `internal/store/queries/*.sql` и сгенерированный `internal/store/dbgen/` устраняет класс ошибок рассинхронизации колонок в `Scan(...)`, обеспечивает compile-time проверку типов имен и параметров запросов и унифицирует доступ к PostgreSQL в `PGStore` без изменения внешних контрактов.

## What Changes

1. Добавить/дополнить файлы запросов `internal/store/queries/`:
   - `internal/store/queries/specs.sql`: добавить `ListSpecsByRepo` (с фильтром `repo_name = $1`), переиспользовать существующие `GetSpecIdentity`, `InsertSpec`, `UpdateSpec`, `GetSpecBySlug`, `ApproveSpec` в `multirepo_postgres.go`.
   - `internal/store/queries/multirepo.sql`: перевести все статические запросы к `repositories`, `repo_dependencies`, `task_repositories` и проверку существования задачи `tasks` (14 запросов).
   - `internal/store/queries/action_pages.sql`: перевести все статические CRUD/lookup/transition-запросы к `action_pages` (вставка, чтение по ID / `FOR UPDATE` / `idempotency_key` / `target_id` / dedup-ключу, запись ответа, закрытие).
   - `internal/store/queries/task_mail.sql`: перевести все статические запросы к `task_messages` (вставка, чтение по ID и `idempotency_key`, чтение родителя, привязка `action_page_id`, рекурсивные CTE обхода предков для лимита хопов/ходов, проверки циклов `consult`, подсчет часовых квот) и все запросы к `capability_maintainers` (`Upsert`, `Delete`, `Get`, `List`).
2. Перегенерировать `internal/store/dbgen/` через `sqlc generate` (с использованием `sqlc.yaml` и `internal/store/schema/schema.sql`).
3. Обновить `internal/store/multirepo_postgres.go`, `internal/store/action_pages_postgres.go` и `internal/store/task_mail_postgres.go` для работы через `s.q` и `s.q.WithTx(tx)` с маппингом `dbgen.*` в доменные типы `store.*`.
4. Явно задокументировать и оставить на параметризованном `pgx`:
   - динамические списочные запросы с опциональными фильтрами, поиском и ACL-подзапросами (`ListActionPages`, `ListTaskMessages`);
   - транзакционные блокировки `pg_advisory_xact_lock(hashtextextended($1, 0))` в `PostTaskMessage`.

## Boundaries & Constraints

- **Always:**
  - Сохранять 100% обратную совместимость публичного и внутреннего API `PGStore`, кодов ошибок (`ErrNotFound`, `ErrConflict`, `ErrActionPageInput`, `ErrTaskMessageInput`, `ErrConsultSelf`, `ErrConsultHopLimit`, `ErrConsultCycle`, `ErrConsultQuotaExceeded`, `ErrPeerConsultTurnLimit`, `ErrRateLimited`) и семантики транзакций/блокировок.
  - Сохранять инвариант изоляции `queries/specs.sql` по `repo_name` (`TestSpecsSQLQueriesScopedByRepoName`).
  - Не менять `go.mod`, `go.sum`, `MemoryStore` и миграции БД.
- **Ask First:**
  - Любые изменения схемы PostgreSQL (`internal/store/migrations/`, `schema.sql`), интерфейсов `internal/store/interface.go` или переписывание динамических ACL-фильтров `ListActionPages` / `ListTaskMessages`.
- **Never:**
  - Не добавлять новые зависимости в `go.mod` ради кодогенерации (использовать `sqlc` как внешний CLI / `go run`).
  - Не ослаблять транзакционные `pg_advisory_xact_lock` или порядок отката `tx.Rollback` перед чтением по `idempotency_key` при `23505`.

## Non-Goals

- Перевод остальных файлов `internal/store/*_postgres.go` (`tasks_sessions_postgres.go`, `agent_leases_postgres.go`, `agent_sessions_postgres.go`, `handoffs_postgres.go`, `postgres_reliability.go`, `actors_postgres.go`) -- может выполняться отдельными изменениями.
- Замена динамических фильтров `ListActionPages` и `ListTaskMessages` на монолитные `COALESCE`/optional-param SQL-запросы.
- Изменение `MemoryStore` или доменных структур `store.*`.
