# Capability: adopt-sqlc-remaining-tables

## ADDED Requirements

### Requirement: Типизированные `sqlc`-запросы для таблиц `multirepo`, `action_pages`, `task_messages` и `capability_maintainers`
When `PGStore` выполняет статические SQL-операции чтения, записи, обновления или удаления в `internal/store/multirepo_postgres.go`, `internal/store/action_pages_postgres.go` и `internal/store/task_mail_postgres.go`, эти запросы SHALL определяться в `internal/store/queries/{specs,multirepo,action_pages,task_mail}.sql` и вызываться через сгенерированный пакет `internal/store/dbgen`, без изменения `go.mod`, `go.sum` и `MemoryStore`.

#### Scenario: Все статические запросы `multirepo_postgres.go` обслуживаются через `dbgen`
- **GIVEN** сгенерированный `internal/store/dbgen/multirepo.sql.go` и обновленный `internal/store/dbgen/specs.sql.go`
- **WHEN** `PGStore` выполняет операции с `specs` (в разрезе `repo_name`), `repositories`, `repo_dependencies` и `task_repositories`
- **THEN** каждый запрос выполняется через `s.q` или `s.q.WithTx(tx)`, `multirepo_postgres.go` не содержит ручного многоколоночного `Scan(...)`, а `TestSpecsSQLQueriesScopedByRepoName` проходит без ошибок

#### Scenario: Статические CRUD- и transition-запросы `action_pages` и `task_mail` выполняются через `dbgen`
- **GIVEN** сгенерированные `internal/store/dbgen/action_pages.sql.go` и `internal/store/dbgen/task_mail.sql.go`
- **WHEN** `PGStore` выполняет `CreateActionPage`, `GetActionPage`, `GetActionPageByIdempotency`, `RecordActionPageResponseTx`, `CloseActionPage`, `PostTaskMessage`, `GetTaskMessage`, `SetTaskMessageActionPage` и операции с `capability_maintainers`
- **THEN** все статические SQL-запросы выполняются через типизированные методы `dbgen.Queries`, а доменные структуры `ActionPage`, `TaskMessage` и `CapabilityMaintainer` сохраняют 100% обратную совместимость полей и дефолтов

### Requirement: Сохранение транзакций, `pg_advisory_xact_lock`, идемпотентности и кодов ошибок в `PGStore`
When `PGStore` выполняет многошаговые операции в транзакциях (`ReplaceRepoDependencies`, `SetTaskRepositories`, `RecordActionPageResponseTx`, `PostTaskMessage`), система SHALL использовать `s.q.WithTx(tx)`, сохранять порядок блокировок `pg_advisory_xact_lock(hashtextextended($1, 0))` и сохранять точную семантику обработки `pgx.ErrNoRows`, `23505` (идемпотентность, дедупликация, `ErrConflict`) и `23503` (`ErrNotFound`).

#### Scenario: Конкурентный `PostTaskMessage` сохраняет сериализацию квот, обход CTE и обработку `23505`
- **GIVEN** `PGStore` подключен к PostgreSQL и агент отправляет сообщения с `idempotency_key`, цепочкой `consult` и часовой квотой
- **WHEN** выполняется `PostTaskMessage` с транзакционным `pg_advisory_xact_lock` и запросами `s.q.WithTx(tx)`
- **THEN** при повторном ключе с тем же `content_sha256` возвращается исходное сообщение (`created=false`), при отличающемся `content_sha256` возвращается `ErrConflict`, а лимиты `MaxConsultHops`, `MaxPeerConsultTurns` и квоты соблюдаются идентично `MemoryStore`

#### Scenario: `RecordActionPageResponseTx` и `SetTaskRepositories` сохраняют атомарность и проверку конфликтов
- **GIVEN** открытая `ActionPage` и задача с привязанными репозиториями
- **WHEN** `RecordActionPageResponseTx` блокирует запись через `GetActionPageByIDForUpdate` в `s.q.WithTx(tx)` или `SetTaskRepositories` заменяет список связей в транзакции
- **THEN** при несовпадении `content_sha256` / статуса или при попытке назначить два `primary`-репозитория возвращается `ErrConflict`, а состояние БД остается атомарно неизменным

### Requirement: Явная граница для динамических списочных запросов `ListActionPages` и `ListTaskMessages`
When `ListActionPages` или `ListTaskMessages` формирует динамическое условие `WHERE` с опциональными фильтрами, подстрочным поиском и условными ACL-подзапросами, эти методы SHALL оставаться на параметризованном `pgx` с явной документацией причины исключения из `sqlc`, не теряя фильтрацию и ACL-ограничения.

#### Scenario: Динамические фильтры и ACL в `ListActionPages` и `ListTaskMessages` работают без регрессий
- **GIVEN** в `PGStore` сохранены записи `action_pages` и `task_messages` с аудиториями `team` и `restricted`
- **WHEN** вызываются `ListActionPages` и `ListTaskMessages` с комбинацией фильтров (`TaskID`, `Status`, `Kind`, `Query`, `ViewerActorID`, `EnforceACL`)
- **THEN** возвращаются только разрешенные по ACL и удовлетворяющие фильтрам записи в прежнем порядке сортировки
