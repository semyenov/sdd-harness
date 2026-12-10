# Tasks: Store MemoryStore to PostgreSQL 17 Migration (Wave 1)

- [ ] 1. Реализовать изолированный PG17 test harness (`internal/store/pg_test_harness_test.go`)
  - [ ] 1.1 Добавить `openIsolatedPostgresStore(t *testing.T) *PostgresStore` с созданием уникальной схемы `test_<prefix>_<rand>`, `search_path=<schema>,public`, прогоном goose-миграций и `DROP SCHEMA ... CASCADE` в `t.Cleanup`.
  - [ ] 1.2 Добавить unit-тест `TestOpenIsolatedPostgresStoreIsolation` на изоляцию двух параллельных схем и корректный `t.Skip` при пустом `SDD_TEST_POSTGRES_DSN`.
  - [ ] 1.3 Проверить: `go test -race ./internal/store -run TestOpenIsolatedPostgresStore` и с одноразовым PG17 (`SDD_TEST_POSTGRES_DSN='postgres://...' go test -race ./internal/store -run TestOpenIsolatedPostgresStore`).

- [ ] 2. Перевести Wave 1 группу тестов на `openIsolatedPostgresStore` и удалить дубли
  - [ ] 2.1 Удалить `internal/store/adrs_memory_test.go` и перевести `internal/store/adrs_pg_test.go` на `openIsolatedPostgresStore`.
  - [ ] 2.2 Консолидировать `core_integrity_test.go` / `core_integrity_pg_test.go`, `tiered_gates_test.go` / `tiered_gates_pg_test.go`, `peer_session_consult_test.go` / `peer_session_consult_pg_test.go` на `openIsolatedPostgresStore`.
  - [ ] 2.3 Перевести `events_before_test.go`, `audit_export_test.go`, `task_subscriptions_test.go` и `agent_sessions_test.go` на `openIsolatedPostgresStore`.
  - [ ] 2.4 Проверить: `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` (с одноразовым контейнером `postgres:17` и его последующим удалением).

- [ ] 3. Добавить guardrail против новых зависимостей на `MemoryStore` в `internal/store/`
  - [ ] 3.1 Пометить `NewMemoryStore()` комментарием `// Deprecated:` для новых тестов `internal/store`.
  - [ ] 3.2 Добавить `internal/store/memory_store_guard_test.go` с проверкой allowlist вызовов `NewMemoryStore(` в `internal/store/*_test.go` и baseline-количества `*_memory.go`.
  - [ ] 3.3 Проверить герметичность (нет обращений к `~/.ctx` и `.worktrees/`).

- [ ] 4. Финальная верификация
  - [ ] 4.1 Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
  - [ ] 4.2 Прогнать `ctx agent arch check --dir .`.
  - [ ] 4.3 Прогнать `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` и удалить временный PG17-контейнер.
