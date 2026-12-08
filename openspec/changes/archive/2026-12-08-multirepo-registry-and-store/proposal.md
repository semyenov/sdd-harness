---
wave: 1
depends_on: []
owned_paths:
  - internal/contracts/
  - internal/store/
---

# Proposal: Фундамент данных Multi-Repo и C4-графа в `internal/store` (`multirepo-registry-and-store`)

## Why

Утвержденные ADR (`03-архитектурная-модель-муль.md` и `01-исполняемая-c4-архитектура.md`) требуют перехода от плоского однорепозиторного пространства имен к каноническому реестру репозиториев (`repositories`), графу межсервисных контрактов (`repo_dependencies`) и кросс-репозиторным задачам (`task_repositories`) с поддержкой полиглотных репо (`~/Alfa/work`: `ri-schemas`, `ri-libs`, `ri-adapter-*`, разные `default_branch`).

## What Changes

С учетом архитектурного ревью Codex (`gpt-6.2-astra`):
1. Добавить миграцию `internal/store/migrations/20261208020000_multirepo_and_c4.sql`:
   - Таблица `repositories` (`repo_id PK`, `display_name`, `default_branch`, `kind`, `stack`, `remote_urls JSONB`, `architecture_json JSONB`, `architecture_sha256`, `updated_at`).
   - Таблица `repo_dependencies` (`consumer_repo_id`, `provider_repo_id`, `contract_slug`, `pinned_sha256`, `drifted`, `updated_at`, PK `(consumer_repo_id, provider_repo_id, contract_slug)`).
   - Таблица `task_repositories` (`task_id`, `repo_id`, `role`, `created_at`, PK `(task_id, repo_id)`).
   - Добавить `repo_name TEXT NOT NULL DEFAULT ''` и `spec_kind TEXT NOT NULL DEFAULT 'internal'` в `specs` (замена `UNIQUE(slug)` на `UNIQUE(repo_name, slug)`).
   - Добавить `repo_name TEXT NOT NULL DEFAULT ''` в `action_pages`, `proposals`, `capability_maintainers` (замена PK `capability_maintainers` на `(repo_name, capability)`).
   - В `down`-миграции: безопасная проверка на дубли перед восстановлением глобального `UNIQUE(slug)`.
2. Добавить доменные типы в `internal/contracts/` и ролевой интерфейс `RepositoryRegistryStore` в `internal/store/interface.go` (включен в `Repository`):
   - `UpsertRepository`, `GetRepository`, `ListRepositories`, `ResolveRepositoryByRemote`.
   - `ReplaceRepoDependencies`, `ListRepoDependencies`, `ListContractConsumers`, `MarkContractDrift` (сравнение `pinned_sha256` с `approved_sha256` поставщика!).
   - `SetTaskRepositories`, `ListTaskRepositories`.
3. Обновить существующие методы `specs` и `capability_maintainers` в `PGStore` и `MemoryStore` (и `sqlc` запросы, если затрагиваются):
   - Все существующие однорепозиторные вызовы (`GetSpecBySlug`, `UpsertSpec`, `ApproveSpec`, `GetCapabilityMaintainer` и др.) строго фильтруют по `repo_name = ''`, чтобы никогда не задевать одноименные спеки других репозиториев!
   - Добавить repo-aware варианты (`UpsertSpecForRepo`, `GetSpecByRepoSlug`, `ApproveSpecForRepo`, `ListSpecsByRepo`) в `SpecProposalStore`.
4. Добавить unit-тесты в `internal/store/multirepo_test.go` (включая приемочный сценарий: один `slug` в `team` и двух разных `repo`, одобрение меняет ровно одну запись; 7 клонов одного remote -> 1 `repo_id`; расчет `MarkContractDrift` строго по `approved_sha256`).

## Boundaries & Constraints

- **Always:** 100% обратная совместимость для всех существующих вызовов (`repo_name = ''`) и всех тестов `internal/store/...`, `internal/api/...`; `go test -race ./internal/store/...` обязан пройти полностью.
- **Ask First:** изменение существующих колонок с потерей данных.
- **Never:** не допускать обновления/одобрения спецификации без фильтрации по `repo_name`.

## Non-Goals

- HTTP API и Веб-UI для `/repos` и `/architecture` (Волны B и C).
- Изоляция `harnessd` и 3-слойный `ctx agent pack` (Волна B).
