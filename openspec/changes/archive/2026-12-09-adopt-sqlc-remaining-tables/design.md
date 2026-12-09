# Design: Перевод оставшихся таблиц PGStore на sqlc (`adopt-sqlc-remaining-tables`)

## Architecture

Существующий `PGStore` уже держит `q *dbgen.Queries` (создается в `NewPGStore` через `dbgen.New(pool)`), поддерживающий `s.q.WithTx(tx)` поверх `pgx.Tx`. Конфигурация `sqlc.yaml` настроена на `sql_package: "pgx/v5"`, `emit_empty_slices: true`, `emit_pointers_for_null_types: true` и переопределения типов:
- `timestamptz` -> `time.Time` / `*time.Time`
- `jsonb` -> `json.RawMessage`
- `uuid` -> `uuid.UUID` / `*uuid.UUID`

Изменение переносит все статические SQL-запросы из трех файлов `PGStore` в `internal/store/queries/*.sql`, оставляя в Go-коде валидацию, нормализацию, оркестрацию транзакций, `pg_advisory_xact_lock`, обработку `pgconn.PgError` и маппинг `dbgen.* -> store.*`.

### Команда генерации `sqlc`

Текущий `internal/store/dbgen/` сгенерирован `sqlc v1.30.0` (см. заголовок `internal/store/dbgen/db.go`). Генерация выполняется из корня репозитория/worktree без модификации `go.mod`:

```sh
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate
```

(либо `sqlc generate`, если бинарник `sqlc` совместимой версии установлен в `PATH`).

### Набор SQL-файлов и запросов

1. **`internal/store/queries/specs.sql`** (дополнение существующего файла):
   - Переиспользуются уже существующие запросы `GetSpecIdentity`, `InsertSpec`, `UpdateSpec`, `GetSpecBySlug`, `ApproveSpec`.
   - Добавляется:
     - `ListSpecsByRepo :many` -- выборка `specs` по `WHERE repo_name = $1 ORDER BY updated_at DESC`.
   - Проверка `TestSpecsSQLQueriesScopedByRepoName` сохраняется: все запросы с `slug` в `WHERE` содержат `repo_name`.

2. **`internal/store/queries/multirepo.sql`** (новый файл, 100% покрытие `multirepo_postgres.go`):
   - `UpsertRepository :one` -- `INSERT INTO repositories ... ON CONFLICT (repo_id) DO UPDATE ... RETURNING ...`
   - `GetRepository :one` -- `SELECT ... FROM repositories WHERE repo_id = $1`
   - `ResolveRepositoryByRemote :one` -- `SELECT ... FROM repositories WHERE remote_urls @> $1::jsonb ORDER BY repo_id ASC LIMIT 1`
   - `ListRepositories :many` -- `SELECT ... FROM repositories ORDER BY repo_id ASC`
   - `RepositoryExists :one` -- `SELECT EXISTS(SELECT 1 FROM repositories WHERE repo_id = $1)` (вызывается внутри транзакции `ReplaceRepoDependencies` через `s.q.WithTx(tx)`)
   - `DeleteRepoDependenciesByConsumer :exec` -- `DELETE FROM repo_dependencies WHERE consumer_repo_id = $1` (в транзакции)
   - `InsertRepoDependency :exec` -- `INSERT INTO repo_dependencies (...) VALUES (..., NOW())` (в транзакции)
   - `ListRepoDependencies :many` -- `SELECT ... FROM repo_dependencies WHERE consumer_repo_id = $1 ORDER BY provider_repo_id ASC, contract_slug ASC`
   - `ListRepoDependents :many` -- `SELECT ... FROM repo_dependencies WHERE provider_repo_id = $1 ORDER BY consumer_repo_id ASC, contract_slug ASC`
   - `MarkContractDrift :many` -- `UPDATE repo_dependencies SET drifted = (pinned_sha256 <> '' AND $3 <> '' AND pinned_sha256 <> $3), updated_at = NOW() WHERE provider_repo_id = $1 AND contract_slug = $2 RETURNING ...`
   - `TaskExists :one` -- `SELECT EXISTS(SELECT 1 FROM tasks WHERE id = $1)` (в транзакции `SetTaskRepositories` через `s.q.WithTx(tx)`)
   - `DeleteTaskRepositories :exec` -- `DELETE FROM task_repositories WHERE task_id = $1` (в транзакции)
   - `InsertTaskRepository :exec` -- `INSERT INTO task_repositories (task_id, repo_id, role, created_at) VALUES ($1, $2, $3, NOW())` (в транзакции)
   - `ListTaskRepositories :many` -- `SELECT task_id, repo_id, role, created_at FROM task_repositories WHERE task_id = $1 ORDER BY repo_id ASC`

3. **`internal/store/queries/action_pages.sql`** (новый файл, все статические запросы `action_pages_postgres.go`):
   - `InsertActionPage :exec` -- вставка новой строки `action_pages` (передает `*uuid.UUID` для `task_id` и `parent_message_id`, `*string` для `recipient_actor_id`, `json.RawMessage` для `options_json` и `sources_json`).
   - `GetActionPageByID :one` -- выборка всех колонок `action_pages` по `id = $1`.
   - `GetActionPageByIDForUpdate :one` -- выборка всех колонок `action_pages` по `id = $1 FOR UPDATE` (внутри транзакции `RecordActionPageResponseTx` через `s.q.WithTx(tx)`).
   - `GetActionPageByIdempotency :one` -- выборка по `created_by = $1 AND idempotency_key = $2`.
   - `FindOpenActionPageByTarget :one` -- выборка по `status = 'open' AND kind = $1 AND target_id = $2 LIMIT 1`.
   - `FindOpenActionPageByDedup :one` -- выборка по `status = 'open' AND kind <> 'signoff' AND created_by = $1 AND task_id = $2 AND recipient_actor_id = $3 AND version_ref = $4 AND requirement_ref = $5 AND mode = $6 LIMIT 1`.
   - `AnswerActionPage :execrows` -- `UPDATE action_pages SET status = $3, response_json = $4, annotations_json = $5, responded_at = $6 WHERE id = $1 AND status = 'open' AND content_sha256 = $2` (внутри транзакции `RecordActionPageResponseTx`).
   - `CloseActionPage :one` -- `UPDATE action_pages SET status = $2, closed_by = NULLIF(NULLIF($3, ''), 'system'), close_reason = $4, closed_at = $5 WHERE id = $1 AND status = 'open' RETURNING ...`.

4. **`internal/store/queries/task_mail.sql`** (новый файл, все статические запросы `task_mail_postgres.go`):
   - `task_messages`:
     - `InsertTaskMessage :exec` -- вставка сообщения (внутри транзакции `PostTaskMessage` через `s.q.WithTx(tx)`).
     - `GetTaskMessageByID :one` -- выборка сообщения по `id = $1`.
     - `GetTaskMessageByIdempotency :one` -- выборка сообщения по `author_actor_id = $1 AND idempotency_key = $2` (используется и через `s.q.WithTx(tx)`, и через `s.q`).
     - `GetTaskMessageParentInfo :one` -- `SELECT task_id, audience FROM task_messages WHERE id = $1` (используется в `PostTaskMessage` и в `CreateActionPage`).
     - `SetTaskMessageActionPage :execrows` -- `UPDATE task_messages SET action_page_id = $2 WHERE id = $1`.
     - `ListTaskMessageTurnAncestors :many` -- рекурсивный CTE обхода `parent_id` глубиной `< 64` для подсчета последовательных ходов агентов (`author_kind, kind`).
     - `ListTaskMessageConsultAncestors :many` -- рекурсивный CTE обхода `parent_id` глубиной `< 64` для проверки `MaxConsultHops` и циклов `consult`.
     - `HasConsultChainCycleBySession :one` -- проверка цикла в цепочке `consult` по `recipient_session_id` и actor-fallback.
     - `HasConsultChainCycleByActor :one` -- проверка цикла в цепочке `consult` по `recipient_actor_id`.
     - `CountRecentAgentConsultMessages :one` -- подсчет `consult`-сообщений агента за последний час.
     - `CountRecentAgentMailMessages :one` -- подсчет не-`status_note` сообщений агента за последний час.
   - `capability_maintainers`:
     - `UpsertCapabilityMaintainer :one` -- `INSERT ... ON CONFLICT (repo_name, capability) DO UPDATE ... RETURNING capability, reviewer_actor_id, updated_at` для `repo_name = ''`.
     - `DeleteCapabilityMaintainer :execrows` -- `DELETE FROM capability_maintainers WHERE repo_name = '' AND capability = $1`.
     - `GetCapabilityMaintainer :one` -- `SELECT capability, reviewer_actor_id, updated_at FROM capability_maintainers WHERE repo_name = '' AND capability = $1`.
     - `ListCapabilityMaintainers :many` -- `SELECT capability, reviewer_actor_id, updated_at FROM capability_maintainers WHERE repo_name = '' ORDER BY capability ASC`.

### План маппинга `dbgen.*` -> доменные структуры `store.*`

- `specRecordFromDB(...)`: переиспользует схему маппинга `SpecRecord` (nullable `*string` -> `""`, `contracts.SpecStatus(row.Status)`, `*time.Time` для `ApprovedAt`, `*string` для `BodyText`).
- `repositoryFromDB(dbgen.Repository) RepositoryRecord`: десериализует `RemoteUrls` (`json.RawMessage` -> `[]string`), переносит `ArchitectureJson` как `json.RawMessage`.
- `repoDependencyFromDB(dbgen.RepoDependency) RepoDependency`: прямой маппинг полей.
- `taskRepositoryLinkFromDB(dbgen.TaskRepository) TaskRepositoryLink`: `TaskID: row.TaskID.String()`.
- `actionPageFromDB(dbgen.ActionPage) (ActionPage, error)`:
  - `ID: row.ID.String()`, nullable `*uuid.UUID` (`TaskID`, `ParentMessageID`) -> `""` или `.String()`.
  - nullable `*string` (`RecipientActorID`, `ClosedBy`) -> `""` или `*ptr`.
  - нормализация дефолтов: `contracts.NormalizeExecutorKind`, `ActionPageKindQuestion`, `GateLevelL2`, `AudienceTeam`.
  - десериализация `OptionsJson`, `SourcesJson`, `ResponseJson` и fallback-мердж `AnnotationsJson` в `Response.Annotations`, полностью повторяющий `scanActionPage`.
- `taskMessageFromDB(dbgen.TaskMessage) TaskMessage`:
  - `ID`, `TaskID`, nullable `*uuid.UUID` (`ParentID`, `ActionPageID`, `DelegationRootID`) -> `""` или `.String()`.
  - nullable `*string` (`RecipientActorID`) -> `""` или `*ptr`.
  - дефолт `Audience = AudienceTeam`, если пусто.
- `capabilityMaintainerFromDB(...) CapabilityMaintainer`: прямой маппинг полей `Capability`, `ReviewerActorID`, `UpdatedAt`.

### Сохранение транзакций, advisory locks и динамических фильтров

- **Транзакции (`s.q.WithTx(tx)`):** `ReplaceRepoDependencies`, `SetTaskRepositories`, `RecordActionPageResponseTx` и `PostTaskMessage` продолжают открывать `tx, err := s.pool.Begin(ctx)` с `defer tx.Rollback(ctx)`, вызывая сгенерированные запросы через `qtx := s.q.WithTx(tx)`. Вызовы `s.appendEventTx(ctx, tx, ...)` остаются внутри той же транзакции.
- **Advisory locks:** вызовы `tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", ...)` в `PostTaskMessage` (`task_mail_turns:<task_id>` и `task_mail_quota:<author>\x00<recipient>`) остаются прямыми `tx.Exec` на прежних позициях до проверок квот/ходов и повторной проверки `idempotency_key`.
- **Обработка ошибок PostgreSQL:** сохраняются проверки `pgx.ErrNoRows` -> `ErrNotFound`, `pgErr.Code == "23505"` (включая явный `_ = tx.Rollback(ctx)` до повторного чтения по `idempotency_key` из пула, чтобы исключить deadlock при `MaxConns=1`), `pgErr.Code == "23503"` -> `ErrNotFound`, а также парсинг `uuid.Parse(...)` до обращения к `dbgen` (чтобы невалидный UUID возвращал ожидаемую доменную ошибку).
- **Динамические фильтры (остаются на параметризованном `pgx`):**
  - `ListActionPages` (`action_pages_postgres.go`): опциональные фильтры (`TaskID`, `RecipientActorID`, `Status`, `Kind`, `GateLevel`, `TargetID`), полнотекстовый `STRPOS`-поиск по `action_pages` и `tasks`, условный ACL-фильтр по `tasks` и `task_workflows` (`jsonb_each`).
  - `ListTaskMessages` (`task_mail_postgres.go`): опциональные фильтры (`TaskID`, `RecipientActorID`, `AuthorActorID`, `Kind`), `STRPOS`-поиск по `task_messages` и `tasks`, условный ACL-фильтр по `tasks`, `task_workflows` и `action_pages`.
  - Для этих двух методов сохраняются `actionPageSelectColumns`/`scanActionPage` и `taskMessageSelectColumns`/`scanTaskMessage` с явным комментарием, почему динамический запрос не переносится в `sqlc`.

## Code Map

- `internal/store/queries/specs.sql` -- добавление `ListSpecsByRepo` с сохранением фильтра `repo_name`.
- `internal/store/queries/multirepo.sql` -- статические SQL-запросы для `repositories`, `repo_dependencies`, `task_repositories` и `TaskExists`.
- `internal/store/queries/action_pages.sql` -- статические SQL-запросы CRUD/lookup/transition для `action_pages`.
- `internal/store/queries/task_mail.sql` -- статические SQL-запросы для `task_messages` (включая CTE и квоты) и `capability_maintainers`.
- `internal/store/dbgen/` -- перегенерированный `sqlc` код (`multirepo.sql.go`, `action_pages.sql.go`, `task_mail.sql.go`, обновленные `specs.sql.go`, `models.go`).
- `internal/store/multirepo_postgres.go` -- перевод всех методов на `s.q` / `s.q.WithTx(tx)` и хелперы маппинга.
- `internal/store/action_pages_postgres.go` -- перевод CRUD/lookup/response/close на `s.q` / `s.q.WithTx(tx)`; `ListActionPages` задокументирован как динамический `pgx`-запрос.
- `internal/store/task_mail_postgres.go` -- перевод `PostTaskMessage`, `GetTaskMessage`, `SetTaskMessageActionPage` и `capability_maintainers` на `s.q` / `s.q.WithTx(tx)`; `pg_advisory_xact_lock` и `ListTaskMessages` задокументированы и сохранены на `pgx`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate` выполняется без ошибок и без изменений в `go.mod` / `go.sum`.
- `go vet ./...` проходит без предупреждений.
- `go test -race ./internal/store/...` (включая `TestSchemaSQLMatchesMigrationsCatalog`, `TestSpecsSQLQueriesScopedByRepoName`, unit- и PG-тесты при наличии `SDD_TEST_POSTGRES_DSN`: `task_mail_pg_test.go`, `schema_sync_test.go`, `action_pages_test.go`, `multirepo_test.go`) подтверждает полную обратную совместимость `PGStore`.
- Автоматический fitness-тест в `internal/store/` проверяет наличие сгенерированных `sqlc`-файлов (`multirepo.sql.go`, `action_pages.sql.go`, `task_mail.sql.go`) и отсутствие ручных `INSERT INTO` / `UPDATE` / `DELETE FROM` в `multirepo_postgres.go` и `action_pages_postgres.go` (а в `task_mail_postgres.go` -- допустимость только `pg_advisory_xact_lock` и динамического `ListTaskMessages`).
