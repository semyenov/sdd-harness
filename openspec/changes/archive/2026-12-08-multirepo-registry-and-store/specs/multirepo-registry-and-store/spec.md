# Capability: multirepo-registry-and-store

## ADDED Requirements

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
