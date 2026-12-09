# Tasks: adopt-sqlc-remaining-tables

## Phase 1: SQL Queries & sqlc Generation

- [x] **1.1 Добавить `sqlc`-запросы для `multirepo`, `action_pages`, `task_mail` и дополнить `specs.sql`**
  - Добавить `ListSpecsByRepo` в `internal/store/queries/specs.sql` (сохраняя обязательный фильтр `repo_name`).
  - Создать `internal/store/queries/multirepo.sql`, `internal/store/queries/action_pages.sql` и `internal/store/queries/task_mail.sql` по списку из `design.md`.
  - Выполнить `go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate` и убедиться, что `internal/store/dbgen/` сгенерирован чисто, а `go.mod` / `go.sum` не изменены.

## Phase 2: PGStore Migration to dbgen

- [x] **2.1 Перевести `internal/store/multirepo_postgres.go` на `dbgen`**
  - Заменить все ручные `s.pool` / `tx` запросы и `Scan(...)` на `s.q` / `s.q.WithTx(tx)` и хелперы маппинга `dbgen -> store`.
  - Сохранить транзакции в `ReplaceRepoDependencies` и `SetTaskRepositories`, проверку `primary`-репозитория и маппинг `23505`/`23503`.
- [x] **2.2 Перевести статические запросы `action_pages_postgres.go` и `task_mail_postgres.go` на `dbgen`**
  - Перевести CRUD, lookup, `FOR UPDATE`, `AnswerActionPage`, `CloseActionPage` в `action_pages_postgres.go` на `s.q` / `s.q.WithTx(tx)` с `actionPageFromDB`.
  - Перевести `PostTaskMessage` (включая CTE, проверки циклов и квот), `GetTaskMessage`, `SetTaskMessageActionPage` и `capability_maintainers` в `task_mail_postgres.go` на `s.q` / `s.q.WithTx(tx)` с `taskMessageFromDB`.
  - Сохранить `pg_advisory_xact_lock`, rollback перед idempotency-чтением при `23505` и задокументированные динамические `ListActionPages` / `ListTaskMessages`.

## Phase 3: Verification

- [x] **3.1 Добавить автоматические проверки и прогнать верификацию**
  - Добавить fitness-тест в `internal/store/` на покрытие `dbgen`-запросами и отсутствие регрессий `specs.sql` / `schema.sql`.
  - Выполнить `go vet ./...`, `go test -race ./internal/store/...` (и интеграционные PG-тесты при наличии `SDD_TEST_POSTGRES_DSN`) и `ctx agent spec validate --dir . --change adopt-sqlc-remaining-tables`.
