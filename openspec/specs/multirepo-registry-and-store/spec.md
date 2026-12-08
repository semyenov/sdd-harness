# Capability: multirepo-registry-and-store

## Requirements

### Requirement: Изоляция спецификаций и мейнтейнеров по `(repo_name, slug)` с полной обратной совместимостью
When спецификации или мейнтейнеры хранятся в `internal/store`, уникальность SHALL обеспечиваться по паре `(repo_name, slug)` для `specs` и `(repo_name, capability)` для `capability_maintainers`, а все однорепозиторные вызовы без `repo_name` SHALL обращаться строго к `repo_name = ''`.

#### Scenario: Одноименный `slug` в `team` и двух разных репозиториях обновляется и утверждается изолированно
- **GIVEN** спецификации с одинаковым `slug = "auth-contract"` в `repo_name = ""`, `"riskint/ri-schemas"` и `"riskint/ri-platform"`
- **WHEN** утверждается спецификация для `"riskint/ri-schemas"`
- **THEN** меняется статус и `approved_sha256` ровно одной записи `"riskint/ri-schemas"`, а записи `""` и `"riskint/ri-platform"` остаются нетронутыми

### Requirement: Реестр `repositories`, граф `repo_dependencies` и расчет `CONTRACT DRIFT`
When `control-plane` регистрирует репозитории и их зависимости по контрактам `(consumer_repo_id, provider_repo_id, contract_slug)`, `RepositoryRegistryStore` SHALL хранить канонический `repo_id` с нормализованными `remote_urls[]`, `default_branch` и `architecture_json`, а `MarkContractDrift` SHALL вычислять `drifted` строго относительно `approved_sha256` поставщика.

#### Scenario: Обновление `approved_sha256` контракта помечает `drifted=true` только у устаревших потребителей
- **GIVEN** два потребителя контракта `("riskint/ri-schemas", "bki-event")` с разными `pinned_sha256`
- **WHEN** вызывается `MarkContractDrift("riskint/ri-schemas", "bki-event", newApprovedSHA)`
- **THEN** потребитель со старым SHA получает `drifted=true`, а потребитель с актуальным SHA остается `drifted=false`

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
