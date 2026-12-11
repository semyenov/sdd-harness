# Спецификация модели данных

## Requirements


### Requirement: Целевые индексы для горячих путей запросов
Схема PostgreSQL SHALL предоставлять индексы для предложений (proposals) по статусу и времени создания, страниц действий (action pages) по родительскому сообщению и событий по идентификатору спецификации.

#### Scenario: Миграция создает целевые индексы
- **GIVEN** база данных PostgreSQL 17 с примененными предыдущими миграциями Goose
- **WHEN** применяется миграция `20261210020000_data_model_wave1_indexes_and_acl.sql`
- **THEN** индексы `idx_proposals_status_created`, `idx_action_pages_parent_msg` и `idx_events_spec_id` существуют в `pg_indexes`.

### Requirement: Векторы полнотекстового поиска для сообщений задач и страниц действий
Таблицы `task_messages` и `action_pages` SHALL поддерживать хранимые генерируемые столбцы `search_vec TSVECTOR` с индексами GIN, а `ListTaskMessages` и `ListActionPages` SHALL выполнять поиск по запросам с помощью `search_vec @@ plainto_tsquery('simple', $q)` с безопасным откатом к поиску по подстроке.

#### Scenario: Поиск работает через search_vec и сохраняет откат к поиску по подстроке
- **GIVEN** задача с `task_message` и `action_page`, содержащими кириллицу и знаки пунктуации
- **WHEN** вызываются `ListTaskMessages` и `ListActionPages` с запросом по целому слову или со специальными символами
- **THEN** подходящие записи возвращаются через `search_vec @@ plainto_tsquery('simple', $q)` и откат к поиску по подстроке без регрессий.

### Requirement: Единый список контроля доступа участников через task_subscriptions
Существующие участники задач и страниц действий SHALL быть дозаполнены в `task_subscriptions` с `source = 'acl_backfill'`, вновь создаваемые или обновляемые задачи и страницы действий SHALL автоматически подписывать своих участников (`created_by`, `assignee_actor_id`, `recipient_actor_id`), а `ListTaskMessages` и `ListActionPages` SHALL проверять ACL участников на уровне задачи через `task_subscriptions`.

#### Scenario: Создатель и исполнитель задачи получают доступ к ограниченным записям через task_subscriptions
- **GIVEN** задача, созданная `dev-1` и позже назначенная `dev-2`, с сообщением задачи с доступом `restricted` и страницей действий с доступом `restricted`
- **WHEN** выполняются запросы `ListTaskMessages` и `ListActionPages` с `EnforceACL=true` для `dev-1` и `dev-2`
- **THEN** и `dev-1`, и `dev-2` имеют строки в `task_subscriptions` и видят ограниченные элементы, тогда как неподписанный актор без прав администратора `outsider` их не видит.

### Requirement: Ключ проекта хранится непосредственно в таблице задач
Таблица `tasks` SHALL хранить `project_key TEXT NOT NULL DEFAULT ''` с уникальным частичным индексом `uq_tasks_project_ticket_key ON tasks (project_key, ticket_key) WHERE ticket_key <> ''`. Существующие сопоставления в `project_task_keys` SHALL быть перенесены в `tasks.project_key`, таблица `project_task_keys` SHALL быть удалена, а `LookupProjectTask`, `ResolveProjectTask` и `UpdateTask` SHALL работать напрямую с `tasks.project_key`.

#### Scenario: Миграция переносит данные в tasks.project_key и удаляет project_task_keys
- **GIVEN** база данных PostgreSQL 17 со строками в `project_task_keys`
- **WHEN** применяется миграция `20261210030000_data_model_wave2_project_key_and_assignments.sql`
- **THEN** `tasks.project_key` содержит перенесенные ключи проектов, индекс `uq_tasks_project_ticket_key` существует, а таблица `project_task_keys` больше не существует.

### Requirement: Нормализованная таблица task_assignments и индексированное чтение горячих данных
Схема PostgreSQL SHALL предоставлять таблицу `task_assignments(task_id, requirement_ref, assignee_actor_id, reviewer_actor_id, status, coverage_json, updated_at)` с индексами `idx_task_assignments_assignee` и `idx_task_assignments_reviewer`. Существующие записи `task_workflows.record->'assignments'` SHALL быть перенесены в `task_assignments`, а участники рабочих процессов SHALL быть дозаполнены в `task_subscriptions` с `source = 'acl_backfill'`. `WriteWorkflow` SHALL поддерживать синхронизацию `task_assignments` и `task_subscriptions`, а `MyProjectAssignments`, `ListTaskMessages` и `ListActionPages` SHALL выполнять запросы к `task_assignments` и `task_subscriptions` без использования `jsonb_each`.

#### Scenario: Назначения рабочего процесса и ACL работают через task_assignments без jsonb_each
- **GIVEN** проектная задача с назначениями рабочего процесса, записанными через `WriteWorkflow`
- **WHEN** вызываются `MyProjectAssignments`, `ListTaskMessages` и `ListActionPages` для исполнителя и ревьюера
- **THEN** `task_assignments` содержит нормализованные строки, `MyProjectAssignments` возвращает активные назначения для исполнителя, а ограниченные сообщения и страницы действий видны исполнителю и ревьюеру и скрыты от неподписанных сторонних пользователей.

### Requirement: Однонаправленный внешний ключ между предложениями и задачами
Поле `proposals.task_uuid` (индексированное с помощью `idx_proposals_task_uuid`) SHALL быть единственным внешним ключом, связывающим предложение с его задачей. Поле `tasks.source_proposal_id` и ограничение `uq_tasks_source_proposal_id` SHALL быть удалены после дозаполнения всех отсутствующих значений `proposals.task_uuid`. Операции хранилища (`CreateTask`, `GetTask`, `ListTasks`, `LinkProposalTask`) SHALL читать и записывать связь между предложением и задачей через `proposals.task_uuid`.

#### Scenario: Миграция удаляет tasks.source_proposal_id после дозаполнения proposals.task_uuid
- **GIVEN** база данных PostgreSQL 17 с задачей, связанной через `tasks.source_proposal_id`
- **WHEN** применяется миграция `20261210040000_data_model_wave3_fk_and_dedup.sql`
- **THEN** `proposals.task_uuid` содержит идентификатор задачи, `tasks.source_proposal_id` и `uq_tasks_source_proposal_id` больше не существуют, а `GetTask` / `LinkProposalTask` продолжают определять `SourceProposalID` через `proposals.task_uuid`.

### Requirement: Однонаправленный внешний ключ между сообщениями задач и страницами действий
Поле `action_pages.parent_message_id` (индексированное с помощью `idx_action_pages_parent_msg`) SHALL быть единственным внешним ключом, связывающим страницу действий с ее родительским сообщением задачи. Поле `task_messages.action_page_id` SHALL быть удалено после дозаполнения всех отсутствующих значений `action_pages.parent_message_id`. Операции хранилища (`CreateTaskMessage`, `GetTaskMessage`, `ListTaskMessages`, `AttachTaskMessageActionPage`) SHALL определять и сохранять связь через `action_pages.parent_message_id`.

#### Scenario: Миграция удаляет task_messages.action_page_id после дозаполнения action_pages.parent_message_id
- **GIVEN** база данных PostgreSQL 17 с сообщением, связанным через `task_messages.action_page_id`
- **WHEN** применяется миграция `20261210040000_data_model_wave3_fk_and_dedup.sql`
- **THEN** `action_pages.parent_message_id` содержит идентификатор сообщения, `task_messages.action_page_id` больше не существует, а `GetTaskMessage` / `AttachTaskMessageActionPage` определяют `ActionPageID` через `action_pages.parent_message_id`.

### Requirement: Нормализованные закрепления материалов задачи без tasks.pinned_uris_json
Таблица `task_material_pins` SHALL быть единственным источником истины для закрепленных URI задачи. Поле `tasks.pinned_uris_json` SHALL быть удалено после переноса всех немигрированных URI в `task_material_pins`. Операции `CreateTask`, `GetTask`, `ListTasks` и `UpdateTask` SHALL читать и записывать закрепленные URI исключительно через `task_material_pins`.

#### Scenario: Миграция удаляет tasks.pinned_uris_json после переноса данных в task_material_pins
- **GIVEN** база данных PostgreSQL 17 с URI в поле `tasks.pinned_uris_json`
- **WHEN** применяется миграция `20261210040000_data_model_wave3_fk_and_dedup.sql`
- **THEN** `task_material_pins` содержит все перенесенные URI, поле `tasks.pinned_uris_json` больше не существует, а `GetTask` / `UpdateTask` читают и записывают закрепленные URI через `task_material_pins`.
