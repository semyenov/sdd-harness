# Design: Store MemoryStore to PostgreSQL 17 Migration (Wave 1)

## Architecture & C3 Boundaries

Изменение полностью локализовано в компоненте `internal/store` (слой хранения данных `ctx-serve`), не меняет границы C3 в `openspec/architecture.yaml` и не затрагивает границу OpenViking AGPL-3.0 (OpenViking не участвует в тестах `internal/store`).

### Текущее состояние `internal/store/`

Аудит `internal/store/*memory*.go` (5 082 строки):
- `memory.go` (788), `memory_reliability.go` (906), `tasks_sessions_memory.go` (523), `task_mail_memory.go` (459), `action_pages_memory.go` (388), `multirepo_memory.go` (379), `handoffs_memory.go` (343), `adrs_memory.go` (333), `agent_leases_memory.go` (251), `actors_memory.go` (167), `task_subscriptions_memory.go` (163), `agent_sessions_memory.go` (158), `memory_test.go` (120), `adrs_memory_test.go` (104).

Внешние пакеты (`internal/api/`, `internal/mcp/`, `internal/harness/`, `internal/contextpack/`, `internal/sources/`, `internal/notify/`, `internal/ctxclient/`) активно вызывают `store.NewMemoryStore()`. Поэтому Wave 1 строит фундамент для поэтапного вывода `MemoryStore`: изолированный PG17 harness, перевод первой партии store-тестов и автоматический guardrail против новых зависимостей на `MemoryStore` в `internal/store/`.

## Data Ownership & Isolated PG17 Test Harness

### `openIsolatedPostgresStore(t *testing.T) *PostgresStore`

Файл: `internal/store/pg_test_harness_test.go`.

1. **Проверка DSN**:
   - Читает `strings.TrimSpace(os.Getenv("SDD_TEST_POSTGRES_DSN"))`.
   - Если переменная пуста, вызывает `t.Skip("SDD_TEST_POSTGRES_DSN not set")`.
2. **Генерация имени схемы**:
   - Формирует уникальное безопасное имя схемы: `test_<prefix>_<random_hex>` (только `[a-z0-9_]`, длина <= 63 байта согласно лимиту идентификаторов PostgreSQL).
   - Использует `pgx.Identifier{schemaName}.Sanitize()` для DDL-операций (`CREATE SCHEMA`, `DROP SCHEMA`).
3. **Изоляция `search_path`**:
   - Подключается к базовому DSN, выполняет `CREATE SCHEMA <schemaName>`.
   - Формирует производный DSN с параметром `search_path=<schemaName>,public` (чтобы расширения вроде `pg_trgm`, установленные в `public`, оставались доступны, а все таблицы и `goose_db_version` создавались строго в `<schemaName>`).
   - Открывает `*PostgresStore` через `OpenPostgres(ctx, scopedDSN)` и применяет миграции (`ApplyMigrations`).
4. **Гарантированная очистка (`t.Cleanup`)**:
   - Закрывает пул `*PostgresStore`.
   - Через административное соединение выполняет `DROP SCHEMA IF EXISTS <schemaName> CASCADE`.
   - При ошибке очистки логирует предупреждение или фейлит тест, не оставляя висящих соединений.

## Migration Scope (Wave 1 Batch)

Первая волна переводит на `openIsolatedPostgresStore(t)` и устраняет дублирование `MemoryStore` в следующих тестах `internal/store/`:
1. **ADRs**: удаление `adrs_memory_test.go`, перевод `adrs_pg_test.go` на `openIsolatedPostgresStore`.
2. **Core Integrity**: перевод `core_integrity_pg_test.go` на `openIsolatedPostgresStore`, перенос уникальных проверок из `core_integrity_test.go` и удаление дублирующего `MemoryStore`-прогона.
3. **Tiered Gates**: перевод `tiered_gates_pg_test.go` на `openIsolatedPostgresStore`, консолидация с `tiered_gates_test.go`.
4. **Peer Session Consult**: перевод `peer_session_consult_pg_test.go` на `openIsolatedPostgresStore`, консолидация с `peer_session_consult_test.go`.
5. **Events & Audit Export**: перевод `events_before_test.go` и `audit_export_test.go` на `openIsolatedPostgresStore`.
6. **Task Subscriptions & Agent Sessions**: перевод `task_subscriptions_test.go` и `agent_sessions_test.go` на `openIsolatedPostgresStore`.

## MemoryStore Guardrail (`memory_store_guard_test.go`)

- AST/текстовый тест в `internal/store/memory_store_guard_test.go` сканирует `internal/store/*_test.go` и проверяет:
  1. Ни один новый тестовый файл (не входящий в явный allowlist оставшихся для Wave 2/3 файлов) не вызывает `NewMemoryStore(`.
  2. Ни один файл из Wave 1 batch не содержит вызовов `NewMemoryStore(`.
  3. Количество файлов `*_memory.go` в `internal/store/` не превышает зафиксированный baseline (12 production-файлов).

## Error Handling & Security

- При недоступном PostgreSQL (когда `SDD_TEST_POSTGRES_DSN` задан, но БД недоступна или невалидна) `openIsolatedPostgresStore` обязан немедленно завершать тест с ошибкой (`t.Fatalf`), а не молча откатываться на `MemoryStore` (fail-closed).
- DSN в сообщениях об ошибках не логирует сырые пароли (маскируется или выводится только текст ошибки драйвера без полного URI).
- Никакие локальные файлы (`~/.ctx`, `.worktrees/`) не затрагиваются.
