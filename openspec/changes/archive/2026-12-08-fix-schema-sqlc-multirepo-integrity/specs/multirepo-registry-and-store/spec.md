# Capability: multirepo-registry-and-store

## ADDED Requirements

### Requirement: Изоляция `sqlc`-запросов `specs.sql` по `(repo_name, slug)`
When в `internal/store/queries/specs.sql` выполняется чтение, обновление или утверждение спецификации по `slug`, каждый такой запрос SHALL фильтровать также по `repo_name`, исключая случайное изменение или ошибку `:one` при совпадении `slug` в разных репозиториях.

#### Scenario: Аудит `specs.sql` подтверждает обязательный фильтр `repo_name`
- **GIVEN** файл `internal/store/queries/specs.sql` и сгенерированный `internal/store/dbgen/specs.sql.go`
- **WHEN** выполняется автоматический тест изоляции запросов `specs.sql`
- **THEN** ни один запрос к `specs` с условием по `slug` не обходится без условия по `repo_name`

### Requirement: Не более одного `primary`-репозитория на командную задачу
When вызывается `SetTaskRepositories(taskID, links)` или выполняется запись в `task_repositories`, система SHALL допускать не более одной связи с `role = 'primary'` для одного `task_id` и SHALL возвращать `ErrConflict` при попытке назначить два и более разных `primary`-репозитория одной задаче.

#### Scenario: Попытка назначить два `primary`-репозитория одной задаче отклоняется с `ErrConflict`
- **GIVEN** зарегистрированы задача `T` и два репозитория `repo-a` и `repo-b`
- **WHEN** вызывается `SetTaskRepositories(T, [{repo-a, primary}, {repo-b, primary}])`
- **THEN** и `MemoryStore`, и `PGStore` возвращают `ErrConflict`, а прежний список связей задачи остается неизменным
