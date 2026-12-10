# Proposal: Store MemoryStore to PostgreSQL 17 Migration (Wave 1)

## Why

Пакет `internal/store/` содержит 14 файлов реализации `MemoryStore` (`memory.go`, `memory_reliability.go`, `*_memory.go`, `memory_test.go`, `adrs_memory_test.go`) общим объемом **5 082 строки кода**, дублирующих бизнес-логику PostgreSQL 17 в Go-мапах. Это создает системные проблемы:

1. Каждое изменение схемы БД или SQL-запросов требует двойной реализации (PostgreSQL 17 + `MemoryStore`), замедляя разработку.
2. Поведение in-memory мап расходится с реальным PostgreSQL 17 (транзакции, ограничения целостности, индексы, `search_path`, FTS/trigram, конкурентный доступ).
3. Существующие `*_pg_test.go` в `internal/store/` дублируют шаблонный код подключения к `SDD_TEST_POSTGRES_DSN` и запускают миграции в общей схеме `public`, что мешает параллельному выполнению и изоляции тестов.

При этом `NewMemoryStore()` все еще используется внешними пакетами (`internal/api/`, `internal/mcp/`, `internal/harness/`, `internal/contextpack/`, `internal/sources/`, `internal/notify/`), которые находятся вне `owned_paths` данного этапа.

## What Changes

В рамках Wave 1 (строго в границах `internal/store/`):

1. **Единый изолированный PG17 test harness (`internal/store/pg_test_harness_test.go`)**:
   - Предоставить хелпер `openIsolatedPostgresStore(t *testing.T) *PostgresStore`, который читает `SDD_TEST_POSTGRES_DSN` (пропуская тест через `t.Skip`, если DSN не задан), создает уникальную схему `test_<sanitized_name>_<rand>` в PostgreSQL 17, настраивает `search_path` на эту схему, прогоняет все goose-миграции и гарантированно удаляет схему (`DROP SCHEMA ... CASCADE`) в `t.Cleanup`.
2. **Миграция первой группы store-тестов на изолированный PG17 harness и удаление дублирующих `MemoryStore`-тестов**:
   - Удалить дублирующий `internal/store/adrs_memory_test.go` (104 строки), переведя `adrs_pg_test.go` на `openIsolatedPostgresStore`.
   - Перевести `core_integrity_test.go` / `core_integrity_pg_test.go`, `tiered_gates_test.go` / `tiered_gates_pg_test.go`, `peer_session_consult_test.go` / `peer_session_consult_pg_test.go`, `events_before_test.go`, `audit_export_test.go`, `task_subscriptions_test.go` и `agent_sessions_test.go` на единый изолированный PG17 harness, устранив дублирующие прогоны через `MemoryStore` там, где проверяется поведение хранилища.
3. **Защита от разрастания `MemoryStore` (guardrail)**:
   - Пометить `NewMemoryStore()` как `Deprecated` для новых тестов в `internal/store/`.
   - Добавить тест-ограничитель (`memory_store_guard_test.go`), который фиксирует допустимый список legacy-файлов в `internal/store/`, ссылающихся на `NewMemoryStore()`, и падает при появлении новых `*_memory.go` или новых обращений к `NewMemoryStore()` внутри `internal/store/*_test.go`.

## Boundaries & Constraints

- **Allowed paths (`owned_paths`)**: `openspec/changes/store-memorystore-pg17-migration-wave1/`, `internal/store/`.
- **Forbidden paths**: `internal/api/`, `internal/sources/`, `cmd/`, `internal/mcp/`, `internal/harness/`, `internal/contextpack/` не изменяются в Wave 1.
- **Стек**: чистый Go 1.26+, `jackc/pgx/v5`, `pressly/goose/v3`, `postgres:17`. Никаких сторонних testcontainers-демонов или не-Go зависимостей.
- **Герметичность**: тесты не должны трогать `~/.ctx`, `.worktrees/` или оставлять мусорные схемы в тестовой БД после завершения.
- **Обратная совместимость Wave 1**: `NewMemoryStore()` и его реализация интерфейса `Repository` остаются рабочими для внешних пакетов до Wave 2/3.

## Non-Goals

- Полное удаление `MemoryStore` (`memory.go`, `memory_reliability.go`, `*_memory.go`) в Wave 1 (заблокировано зависимостями в `internal/api/`, `internal/sources/`, `internal/mcp/` и др., которые мигрируют в Wave 2/3).
- Изменение production-схемы PostgreSQL 17, SQL-миграций или интерфейса `store.Repository`.
- Изменение `Makefile` или CI-пайплайнов за пределами существующего `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres`.
