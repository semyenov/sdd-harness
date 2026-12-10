# Delta Specification: team-hub-and-auth (Store MemoryStore to PG17 Migration Wave 1)

## ADDED Requirements

### Requirement: Isolated PostgreSQL 17 Test Harness in internal/store

Пакет `internal/store` MUST предоставлять единый тестовый хелпер `openIsolatedPostgresStore(t *testing.T) *PostgresStore` для запуска тестов хранилища против реального PostgreSQL 17 в изолированной схеме на каждый тест.

- Хелпер MUST создавать уникальную схему PostgreSQL 17 с валидным идентификатором (не более 63 байт) и настраивать `search_path=<schema>,public`.
- Хелпер MUST применять все миграции `goose` внутри изолированной схемы.
- Хелпер MUST гарантированно закрывать пул соединений и удалять созданную схему (`DROP SCHEMA IF EXISTS ... CASCADE`) в `t.Cleanup`.
- При отсутствии переменной окружения `SDD_TEST_POSTGRES_DSN` хелпер MUST пропускать тест через `t.Skip`.
- При заданном, но недоступном или невалидном `SDD_TEST_POSTGRES_DSN` хелпер MUST завершать тест с ошибкой (`t.Fatalf`) и MUST NOT откатываться на `MemoryStore`.

#### Scenario: Parallel tests run in isolated PG17 schemas without state leakage
- **GIVEN** запущенный экземпляр PostgreSQL 17 и заданная переменная `SDD_TEST_POSTGRES_DSN`
- **WHEN** два параллельных теста вызывают `openIsolatedPostgresStore(t)` и создают сущности с одинаковыми ключами
- **THEN** каждый тест получает собственную схему `test_*`, операции не конфликтуют между собой, а после завершения тестов обе схемы удаляются через `t.Cleanup`

#### Scenario: Missing SDD_TEST_POSTGRES_DSN skips PG17 store test cleanly
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` не задана (пустая строка)
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест корректно пропускается через `t.Skip` без падения и без обращения к хостовым ресурсам

#### Scenario: Unreachable SDD_TEST_POSTGRES_DSN fails closed without fallback
- **GIVEN** переменная окружения `SDD_TEST_POSTGRES_DSN` указывает на недоступный или невалидный адрес PostgreSQL
- **WHEN** тест вызывает `openIsolatedPostgresStore(t)`
- **THEN** тест завершается с ошибкой (`t.Fatalf`) и не выполняет fallback на `MemoryStore`

### Requirement: Wave 1 Store Test Migration and MemoryStore Growth Guardrail

Первая волна миграции в `internal/store/` MUST перевести целевые тесты хранилища (`adrs`, `core_integrity`, `tiered_gates`, `peer_session_consult`, `events_before`, `audit_export`, `task_subscriptions`, `agent_sessions`) на `openIsolatedPostgresStore` и MUST предотвратить появление новых зависимостей на `MemoryStore` внутри `internal/store/`.

- Дублирующий файл `internal/store/adrs_memory_test.go` MUST быть удален.
- Целевые тестовые файлы Wave 1 MUST NOT вызывать `NewMemoryStore()`.
- Автоматический guardrail-тест `memory_store_guard_test.go` MUST проверять, что в `internal/store/*_test.go` не добавляются новые вызовы `NewMemoryStore(` сверх зафиксированного allowlist для Wave 2/3, и что число файлов `*_memory.go` не растет.
- Существующий публичный конструктор `NewMemoryStore()` MUST оставаться работоспособным для внешних пакетов (`internal/api/`, `internal/sources/`, `internal/mcp/` и др.) в рамках Wave 1.

#### Scenario: Guardrail passes for Wave 1 migrated store package
- **GIVEN** целевые тесты Wave 1 переведены на `openIsolatedPostgresStore`, а `adrs_memory_test.go` удален
- **WHEN** выполняется `go test -race ./internal/store -run TestMemoryStoreGuardrail`
- **THEN** тест проходит успешно, подтверждая отсутствие новых вызовов `NewMemoryStore(` и новых `*_memory.go` файлов

#### Scenario: Guardrail rejects unauthorized NewMemoryStore usage in internal/store tests
- **GIVEN** в `internal/store/` добавлен новый тестовый файл или возвращен вызов `NewMemoryStore(` в мигрированный файл Wave 1
- **WHEN** выполняется `TestMemoryStoreGuardrail` (или внутренняя функция проверки allowlist на тестовом каталоге `t.TempDir()`)
- **THEN** проверка возвращает ошибку с указанием имени файла-нарушителя

## Scenario-to-Test Traceability

| Scenario | Planned Automated Test |
| --- | --- |
| Parallel tests run in isolated PG17 schemas without state leakage | `internal/store/pg_test_harness_test.go::TestOpenIsolatedPostgresStoreIsolation` |
| Missing SDD_TEST_POSTGRES_DSN skips PG17 store test cleanly | `internal/store/pg_test_harness_test.go::TestOpenIsolatedPostgresStoreSkipsWithoutDSN` |
| Unreachable SDD_TEST_POSTGRES_DSN fails closed without fallback | `internal/store/pg_test_harness_test.go::TestOpenIsolatedPostgresStoreFailsOnInvalidDSN` |
| Guardrail passes for Wave 1 migrated store package | `internal/store/memory_store_guard_test.go::TestMemoryStoreGuardrail` |
| Guardrail rejects unauthorized NewMemoryStore usage in internal/store tests | `internal/store/memory_store_guard_test.go::TestMemoryStoreGuardrailRejectsUnauthorizedUsage` |
