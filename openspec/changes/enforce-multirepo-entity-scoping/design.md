# Design: enforce-multirepo-entity-scoping

## 1. Database Schema, Backfill Migration, and Indexes

### 1.1 Migration (`internal/store/migrations/20261210060000_multirepo_entity_scoping.sql`)

Новая Goose-миграция выполняет два шага:

1. **Идемпотентный backfill `repo_name`** для существующих строк с пустым `repo_name = ''`:
   - Для `proposals`:
     - Приоритет 1: из связанной спецификации (`specs.repo_name`) по `proposals.spec_id`, если `specs.repo_name <> ''`.
     - Приоритет 2: из `task_repositories.repo_id` по `proposals.task_uuid` (предпочитая `role = 'primary'`, иначе минимальный `repo_id`).
   - Для `action_pages`:
     - Из `task_repositories.repo_id` по `action_pages.task_id` (предпочитая `role = 'primary'`, иначе минимальный `repo_id`).
2. **Составные индексы** для фильтрации по репозиторию и статусу с сортировкой по дате создания:
   - `CREATE INDEX IF NOT EXISTS idx_proposals_repo_status_created ON proposals (repo_name, status, created_at DESC);`
   - `CREATE INDEX IF NOT EXISTS idx_action_pages_repo_status_created ON action_pages (repo_name, status, created_at DESC);`

Аналогичные индексы добавляются в `internal/store/schema/schema.sql`.

### 1.2 `sqlc` Queries

- `internal/store/queries/proposals.sql`:
  - `InsertProposal`: добавить колонку `repo_name` (`sqlc.arg(repo_name)`).
  - `GetProposal`: возвращать `pr.repo_name`.
  - `ListProposals`: возвращать `pr.repo_name` и фильтровать по статусу и репозиторию:
    `WHERE ($1 = '' OR pr.status = $1) AND ($2 = '' OR pr.repo_name = $2) ORDER BY pr.created_at DESC`.
- `internal/store/queries/action_pages.sql`:
  - `InsertActionPage`: добавить колонку `repo_name` в список вставляемых полей.
  - Запросы выборки (`SELECT * FROM action_pages`) автоматически включают `repo_name`; динамический `ListActionPages` в `PGStore` дополняется условием `repo_name = $N` при непустом `filter.RepoName`.
- `internal/store/pg_tasks.go` (и `MemoryStore`):
  - `ListTasks` при непустом `filter.RepoID` добавляет SQL-фильтр `EXISTS (SELECT 1 FROM task_repositories tr WHERE tr.task_id = t.id AND tr.repo_id = $N)`.

## 2. Store Contracts and Parity (`PGStore` and `MemoryStore`)

### 2.1 Models and Filters

- `ProposalRecord` (`internal/store/interface.go`): добавить поле `RepoName string` (`json:"repo_name,omitempty"`).
- `ActionPage` (`internal/store/action_pages.go`): добавить поле `RepoName string` (`json:"repo_name,omitempty"`), нормализуемое через `strings.TrimSpace` в `Normalize()`.
  - Примечание по `ComputeContentSHA256`: для сохранения обратной совместимости канонического SHA-256 существующих страниц `RepoName` включается в `canonicalActionPageSnapshot` с `omitempty` (пустой `RepoName` не меняет хэш legacy-страниц).
- `TaskFilter` (`internal/store/interface.go`): добавить поле `RepoID string`.
- `ActionPageFilter` (`internal/store/action_pages.go`): добавить поле `RepoName string`.
- `ProposalFilter` (`internal/store/interface.go`): ввести структуру:
  ```go
  type ProposalFilter struct {
      Status   contracts.ProposalStatus
      RepoName string
  }
  ```
  Метод `ListProposalsFiltered(ctx context.Context, filter ProposalFilter) ([]ProposalRecord, error)` (или расширение `ListProposals` с сохранением совместимости через обертку) реализуется одинаково в `PGStore` и `MemoryStore`.
- `CreateProposal`: поддержать передачу `repoName` (например, через `CreateProposalInput` или опциональный параметр/метод `CreateProposalForRepo`, сохраняя обратную совместимость существующих вызовов).

### 2.2 Parity Guarantees

`MemoryStore` и `PGStore` обязаны демонстрировать идентичное поведение для:
- сохранения и чтения `RepoName` в `proposals` и `action_pages`;
- фильтрации `ListTasks(filter.RepoID)`, `ListProposalsFiltered(filter.RepoName, filter.Status)`, `ListActionPages(filter.RepoName, filter.Status)`;
- привязки `task_repositories` при создании задачи.

## 3. REST API Contracts and Validation Rules

### 3.1 Query Filtering (`?repo=`)

- `GET /api/v1/tasks`: добавить `Repo string` (`query:"repo"`), передавать в `TaskFilter.RepoID`.
- `GET /api/v1/proposals`: добавить `Repo string` (`query:"repo"`), передавать в `ProposalFilter.RepoName`.
- `GET /api/v1/pages`: добавить `Repo string` (`query:"repo"`), передавать в `ActionPageFilter.RepoName`.

При пустом `?repo=` фильтрация по репозиторию не применяется (возвращаются сущности всех репозиториев и legacy-сущности с пустым `repo_name`).

### 3.2 Creation, Inheritance, and Validation (`422 Unprocessable Entity`)

Общее правило валидации `repo_id`:
- Любой явно переданный `repo_id` (или элемент `repo_ids`) нормализуется (`strings.TrimSpace`) и проверяется на существование в таблице `repositories` через `GetRepository`.
- Если указанный `repo_id` не зарегистрирован в `repositories`, API MUST вернуть `422 Unprocessable Entity` с понятным сообщением об ошибке.

#### `POST /api/v1/tasks`
- Принимает опциональные поля `repo_id string` (`json:"repo_id,omitempty"`) и `repo_ids []string` (`json:"repo_ids,omitempty"`).
- Если переданы и `repo_id`, и `repo_ids`, итоговый список дедуплицируется; `repo_id` (или первый элемент `repo_ids`, если `repo_id` пуст) получает роль `primary`, остальные -- роль `affected`.
- Если передан `spec_id` со спецификацией, у которой заполнен `spec.RepoName`:
  - Если `repo_id`/`repo_ids` не указаны, задача автоматически наследует `spec.RepoName` с ролью `primary`.
  - Если `repo_id`/`repo_ids` указаны явно, но `spec.RepoName` отсутствует в итоговом множестве репозиториев задачи, API возвращает `422 Unprocessable Entity` (конфликт репозиториев).
- После создания задачи привязки сохраняются через `SetTaskRepositories`.

#### `POST /api/v1/proposals`
- Принимает опциональное поле `repo_id string` (`json:"repo_id,omitempty"`).
- Разрешение репозитория:
  - Если передан `repo_id`, проверяется его наличие в `repositories` (иначе `422`).
  - Если передан `spec_id`, проверяется `spec.RepoName` (если непустой).
  - Если передан `task_uuid`, проверяются привязанные `task_repositories` задачи (если есть; для наследования берется `primary`, иначе первый по алфавиту `repo_id`).
  - **Проверка конфликтов**:
    - Если явно заданный `repo_id` не совпадает с непустым `spec.RepoName` -> `422 Unprocessable Entity`.
    - Если явно заданный `repo_id` не входит в непустой список `task_repositories` задачи -> `422 Unprocessable Entity`.
    - Если `spec_id` и `task_uuid` оба указаны, имеют непустые репозитории, и `spec.RepoName` не входит в `task_repositories` задачи -> `422 Unprocessable Entity`.
  - **Наследование**: если `repo_id` не указан явно, значение наследуется из `spec.RepoName`, иначе из `primary` (или первого) репозитория задачи.
- Итоговый `repo_name` сохраняется в `proposals.repo_name` и возвращается в `ProposalRecord`.

#### `POST /api/v1/pages`
- Принимает опциональное поле `repo_id string` (`json:"repo_id,omitempty"`).
- Разрешение репозитория:
  - Если передан `repo_id`, проверяется его наличие в `repositories` (иначе `422`).
  - Если передан `task_id`, загружаются `task_repositories` задачи.
  - **Проверка конфликтов**: если явно заданный `repo_id` не входит в непустой список `task_repositories` задачи -> `422 Unprocessable Entity`.
  - **Наследование**: если `repo_id` не указан явно и у задачи есть `task_repositories`, наследуется `primary` (или первый) `repo_id`.
- Итоговый `repo_name` сохраняется в `action_pages.repo_name` и возвращается в `ActionPage`.

## 4. Verification Strategy

- Unit и HTTP API тесты на `MemoryStore` покрывают все сценарии `spec.md` (валидация, наследование, конфликты `422`, фильтрация `?repo=`, обратная совместимость).
- Интеграционные тесты паритета на PostgreSQL 17 (`SDD_TEST_POSTGRES_DSN=... make test-postgres`) проверяют:
  - применение Goose-миграции и backfill `proposals.repo_name` / `action_pages.repo_name`;
  - наличие составных индексов `(repo_name, status, created_at DESC)`;
  - идентичность результатов `ListTasks`, `ListProposalsFiltered`, `ListActionPages` и создания сущностей между `MemoryStore` и `PGStore`.
