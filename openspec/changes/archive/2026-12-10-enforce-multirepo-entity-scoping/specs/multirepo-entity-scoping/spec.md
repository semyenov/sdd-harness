# Specification: Multi-Repo Entity Scoping

## ADDED Requirements

### Requirement: Персистентность repo_name, backfill-миграция и составные индексы для proposals и action_pages
Хранилища `PGStore` и `MemoryStore` MUST сохранять и возвращать поле `repo_name` для записей `proposals` и `action_pages`. Миграция PostgreSQL MUST идемпотентно заполнять пустые значения `repo_name` из связанных `specs` и `task_repositories`, а также создавать составные индексы `(repo_name, status, created_at DESC)` на таблицах `proposals` и `action_pages`.

#### Scenario: Сохранение и чтение repo_name в proposals и action_pages
- **GIVEN** в реестре зарегистрирован репозиторий `service-a`
- **WHEN** создается proposal с `repo_name = "service-a"` и action page с `repo_name = "service-a"`
- **THEN** `GetProposal` и `ListProposalsFiltered` возвращают `RepoName == "service-a"`
- **AND** `GetActionPage` и `ListActionPages` возвращают `RepoName == "service-a"`

#### Scenario: Backfill-миграция заполняет пустые repo_name из specs и task_repositories
- **GIVEN** в PostgreSQL существуют legacy-записи `proposals` с `repo_name = ''`, привязанные к спецификации репозитория `service-a` или к задаче с `task_repositories.repo_id = 'service-b'`, а также `action_pages` с `repo_name = ''`, привязанные к задаче репозитория `service-b`
- **WHEN** применяется Goose-миграция `multirepo_entity_scoping`
- **THEN** у proposal со ссылкой на спецификацию `repo_name` становится `'service-a'`
- **AND** у proposal и action page со ссылкой только на задачу `repo_name` становится `'service-b'`
- **AND** составные индексы `idx_proposals_repo_status_created` и `idx_action_pages_repo_status_created` присутствуют в схеме PostgreSQL

### Requirement: Фильтрация списков tasks, proposals и action_pages по ?repo=
Фильтры хранилища (`TaskFilter.RepoID`, `ProposalFilter.RepoName`, `ActionPageFilter.RepoName`) и HTTP-эндпоинты `GET /api/v1/tasks`, `GET /api/v1/proposals`, `GET /api/v1/pages` MUST поддерживать query-параметр `?repo=<repo_id>` с фильтрацией на уровне SQL/хранилища.

#### Scenario: Фильтрация GET /api/v1/tasks?repo=<repo_id> через task_repositories
- **GIVEN** в хранилище есть задача T1, привязанная к `service-a`, и задача T2, привязанная к `service-b`
- **WHEN** клиент запрашивает `GET /api/v1/tasks?repo=service-a`
- **THEN** ответ `200 OK` содержит задачу T1 и не содержит задачу T2

#### Scenario: Фильтрация GET /api/v1/proposals?repo=<repo_id> и GET /api/v1/pages?repo=<repo_id>
- **GIVEN** в хранилище есть proposals и action pages для `service-a` и `service-b`
- **WHEN** клиент запрашивает `GET /api/v1/proposals?repo=service-a` и `GET /api/v1/pages?repo=service-a`
- **THEN** оба ответа `200 OK` возвращают только записи с `repo_name == "service-a"`

#### Scenario: Обратная совместимость при отсутствии ?repo=
- **GIVEN** в хранилище есть сущности для нескольких репозиториев и legacy-сущности с пустым `repo_name`
- **WHEN** клиент запрашивает `GET /api/v1/tasks`, `GET /api/v1/proposals` или `GET /api/v1/pages` без параметра `repo`
- **THEN** фильтрация по репозиторию не применяется и возвращаются все доступные записи согласно остальным фильтрам

### Requirement: Валидация и наследование репозитория при создании tasks, proposals и action_pages
Эндпоинты `POST /api/v1/tasks`, `POST /api/v1/proposals` и `POST /api/v1/pages` MUST принимать явный `repo_id` (а `POST /api/v1/tasks` также `repo_ids`), проверять существование каждого `repo_id` в реестре `repositories`, автоматически наследовать репозиторий из связанных `spec_id`/`task_id` при отсутствии явного указания и возвращать `422 Unprocessable Entity` при неизвестном `repo_id` или конфликте репозиториев.

#### Scenario: Создание задачи с явными repo_id и repo_ids
- **GIVEN** в реестре зарегистрированы репозитории `service-a` и `service-b`
- **WHEN** клиент отправляет `POST /api/v1/tasks` с `repo_id: "service-a"` и `repo_ids: ["service-a", "service-b"]`
- **THEN** задача создается со статусом `200 OK`
- **AND** в `task_repositories` сохраняется `service-a` с ролью `primary` и `service-b` с ролью `affected`

#### Scenario: Наследование repo_name при создании proposal и action page из task_id или spec_id
- **GIVEN** в реестре зарегистрирован `service-a`, существует спецификация S1 для `service-a` и задача T1, привязанная к `service-a`
- **WHEN** клиент отправляет `POST /api/v1/proposals` с `spec_id: S1` без `repo_id` и `POST /api/v1/pages` с `task_id: T1` без `repo_id`
- **THEN** созданный proposal получает `repo_name == "service-a"`
- **AND** созданная action page получает `repo_name == "service-a"`

#### Scenario: Отклонение с 422 при неизвестном repo_id
- **GIVEN** репозиторий `unknown-repo` отсутствует в таблице `repositories`
- **WHEN** клиент отправляет `POST /api/v1/tasks`, `POST /api/v1/proposals` или `POST /api/v1/pages` с `repo_id: "unknown-repo"`
- **THEN** API возвращает `422 Unprocessable Entity` и сущность не создается

#### Scenario: Отклонение с 422 при конфликте репозиториев между repo_id и spec_id/task_id
- **GIVEN** в реестре зарегистрированы `service-a` и `service-b`, задача T1 привязана только к `service-a`, а спецификация S1 принадлежит `service-a`
- **WHEN** клиент отправляет `POST /api/v1/tasks` с `spec_id: S1` и `repo_id: "service-b"`, либо `POST /api/v1/proposals` с `task_uuid: T1` и `repo_id: "service-b"`, либо `POST /api/v1/pages` с `task_id: T1` и `repo_id: "service-b"`
- **THEN** API возвращает `422 Unprocessable Entity` с описанием конфликта репозиториев

### Requirement: Паритет MemoryStore и PGStore (PostgreSQL 17)
Поведение `MemoryStore` и `PGStore` MUST быть идентичным для всех операций сохранения, чтения и фильтрации `tasks`, `proposals` и `action_pages` по репозиторию и должно проверяться общим набором тестов паритета на PostgreSQL 17.

#### Scenario: Одинаковые результаты фильтрации в MemoryStore и PGStore
- **GIVEN** в `MemoryStore` и `PGStore` (PostgreSQL 17) загружен одинаковый набор репозиториев, задач, предложений и страниц действий
- **WHEN** выполняются `ListTasks(TaskFilter{RepoID: "service-a"})`, `ListProposalsFiltered(ProposalFilter{RepoName: "service-a"})` и `ListActionPages(ActionPageFilter{RepoName: "service-a"})`
- **THEN** оба хранилища возвращают совпадающие множества идентификаторов и заполненные поля `RepoName`
