# Tasks: enforce-multirepo-entity-scoping

## 1. Database Migration, Schema, and sqlc
- [ ] Добавить Goose-миграцию `internal/store/migrations/20261210060000_multirepo_entity_scoping.sql` с backfill `proposals.repo_name` (из `specs` и `task_repositories`), backfill `action_pages.repo_name` (из `task_repositories`) и составными индексами `idx_proposals_repo_status_created` и `idx_action_pages_repo_status_created`.
- [ ] Обновить `internal/store/schema/schema.sql`, добавив составные индексы `(repo_name, status, created_at DESC)` для `proposals` и `action_pages`.
- [ ] Обновить `internal/store/queries/proposals.sql` (`InsertProposal`, `GetProposal`, `ListProposals`) и `internal/store/queries/action_pages.sql` (`InsertActionPage`) для работы с `repo_name` и фильтрации по нему.
- [ ] Перегенерировать `sqlc` (`sqlc generate`).

## 2. Store Layer (`PGStore` and `MemoryStore`)
- [ ] Добавить `RepoName` в `ProposalRecord` и `ActionPage` (включая `Normalize()` и обратно-совместимый `ComputeContentSHA256()`).
- [ ] Добавить `RepoID` в `TaskFilter`, `RepoName` в `ActionPageFilter` и ввести `ProposalFilter` (`Status`, `RepoName`) в `internal/store/interface.go`.
- [ ] Реализовать запись/чтение `repo_name` и фильтрацию по репозиторию в `PGStore` (`tasks`, `proposals`, `action_pages`).
- [ ] Реализовать аналогичную запись/чтение `repo_name` и фильтрацию по репозиторию в `MemoryStore` с полным паритетом с `PGStore`.

## 3. REST API Handlers (`internal/api`)
- [ ] Добавить query-параметр `?repo=` в `GET /api/v1/tasks`, `GET /api/v1/proposals`, `GET /api/v1/pages` и пробросить его в фильтры хранилища.
- [ ] Добавить прием, валидацию и наследование `repo_id` / `repo_ids` в `POST /api/v1/tasks` с сохранением в `task_repositories` и возвратом `422` при неизвестном `repo_id` или конфликте со `spec_id`.
- [ ] Добавить прием, валидацию и наследование `repo_id` в `POST /api/v1/proposals` с возвратом `422` при неизвестном `repo_id` или конфликте со `spec_id`/`task_uuid`.
- [ ] Добавить прием, валидацию и наследование `repo_id` в `POST /api/v1/pages` с возвратом `422` при неизвестном `repo_id` или конфликте с `task_id`.

## 4. Tests and Verification
- [ ] Добавить unit/API-тесты для всех `Scenario:` из `specs/multirepo-entity-scoping/spec.md`.
- [ ] Добавить тесты паритета `MemoryStore` и `PGStore` (включая проверку backfill-миграции и индексов на PostgreSQL 17).
- [ ] Прогнать `make check`, `ctx agent arch check --dir .` и `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` на одноразовом контейнере PostgreSQL 17.
