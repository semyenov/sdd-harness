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

### Requirement: Атомарные мульти-записи в транзакции при создании задачи
`PGStore.CreateTask` SHALL выполнять проверку активного исполнителя, автоматическое выделение `ticket_key`, вставку задачи, опциональную привязку предложения к задаче, вставку записей `task_material_pins` и обновление подписок участников `task_subscriptions` (`created_by` и `assignee_actor_id`) в рамках единой транзакции `pgx.Tx` через `s.q.WithTx(tx)`. `PGStore.CreateTask` MUST NOT опираться на компенсирующий `DELETE` после вставки при привязке предложения; при сбое любой записи в последовательности транзакция MUST откатываться так, чтобы частичные строки задачи, пинов или подписок не сохранялись.

#### Scenario: CreateTask откатывает задачу, пины и подписки при ошибке привязки предложения
- **GIVEN** база данных PostgreSQL 17 с активным актором `dev-1`, подтвержденным материалом `viking_uri = "viking://resources/docs/tx.md"` и предложением `P1`, уже привязанным к существующей задаче `T0` (или несуществующим идентификатором предложения)
- **WHEN** вызывается `PGStore.CreateTask` с `CreatedBy = "dev-1"`, `PinnedURIs = ["viking://resources/docs/tx.md"]` и `SourceProposalID = P1` (или несуществующим идентификатором предложения)
- **THEN** `PGStore.CreateTask` возвращает `ErrConflict` для уже привязанного предложения и `ErrNotFound` для отсутствующего предложения, а в таблицах `tasks`, `task_material_pins` и `task_subscriptions` не появляется новых строк для отмененной задачи.

### Requirement: Fail-closed проброс ошибок курсора и сериализации в снимках восстановления
При чтении `materials` и `specs` внутри `PGStore.CreateRecoverySnapshot` хранилище SHALL проверять `mRows.Err()` и `sRows.Err()` до закрытия каждого курсора и MUST возвращать любую ошибку итерации курсора без коммита транзакции снимка. При сериализации полезной нагрузки элементов `recovery_snapshot_items` метод `PGStore.CreateRecoverySnapshot` MUST пробрасывать ошибки `json.Marshal` и откатывать транзакцию, а не игнорировать ошибки сериализации.

#### Scenario: CreateRecoverySnapshot пробрасывает ошибки курсора и сериализации
- **GIVEN** операция создания снимка восстановления `PGStore`, в которой либо итерация курсора завершается ошибкой, либо значение элемента восстановления не может быть сериализовано через `json.Marshal`
- **WHEN** выполняется `PGStore.CreateRecoverySnapshot` (или его хелпер сериализации элемента)
- **THEN** ошибка возвращается в режиме fail-closed, а в таблицах `recovery_snapshots`, `recovery_leases` и `recovery_snapshot_items` не остается закоммиченных строк.

### Requirement: Fail-closed проброс ошибок в ветке дедупликации CommitSourceVersion
Когда `PGStore.CommitSourceVersion` находит существующую строку `publication_intents`, совпадающую по `in.TransitionKey`, он SHALL пробрасывать ошибки, возвращаемые `getURIOwnershipTx`, чтением/разбором JSON события (кроме `pgx.ErrNoRows`), `tx.Commit`, `GetMaterial` и (при непустом `strings.TrimSpace(in.SpecSlug)`) `GetSpecByRepoSlug`, вместо того чтобы отбрасывать их и возвращать `Deduplicated: true` с пустыми сущностями.

#### Scenario: Ветка дедупликации CommitSourceVersion пробрасывает ошибки хранилища
- **GIVEN** база данных PostgreSQL 17 со строкой `publication_intents` для `transition_key = "k-dedup"`, у которой обращение к `uri_ownership`, материалу или запрошенной спецификации завершается ошибкой (или контекст транзакции отменен до коммита/чтения)
- **WHEN** вызывается `PGStore.CommitSourceVersion` с `TransitionKey = "k-dedup"`
- **THEN** `PGStore.CommitSourceVersion` возвращает ненулевую ошибку и `nil` вместо `*AtomicIngestResult`, а не молча возвращает `Deduplicated: true` с пустым `Material` или `Spec`.

### Requirement: Паритет Wave 1-3 между MemoryStore и PGStore по подпискам, внешним ключам, пинам и проектным назначениям
`MemoryStore` и `PGStore` SHALL сохранять паритет по поведению модели данных Wave 1-3:
- `MemoryStore` SHALL автоматически подписывать участников-людей через `ensureHumanTaskSubscriptionLocked` в `CreateTask` (`created_by`, `assignee_actor_id`), `UpdateTask` (`assignee_actor_id`) и `WriteWorkflow` (исполнители назначений и ожидающий ревьюер), а `MemoryStore.canActorViewTaskLocked` SHALL предоставлять ограниченный доступ при наличии подписки в `m.taskSubscriptions[taskID]`.
- `PGStore.ResolveProjectTask` SHALL автоматически подписывать актора-создателя через `ensureHumanTaskSubscription` внутри своей транзакции.
- `MemoryStore.CreateTask` с `SourceProposalID` SHALL устанавливать `m.proposals[id].TaskUUID` в идентификатор новой задачи, а `PGStore.LinkProposalTask` SHALL возвращать `ErrNotFound` при отсутствии предложения или задачи и `ErrConflict`, если связь уже установлена с другой задачей или предложением.
- `MemoryStore` SHALL синхронизировать `m.pins[taskID]` с подходящими материалами при передаче `PinnedURIs` в `CreateTask` или обновлении через `UpdateTask`.
- `MemoryStore.MyProjectAssignments` SHALL просматривать `m.tasks` по `t.ProjectKey` (а не только `m.projectTasks`), включать назначения с условием `a.Assignee == actor && a.Status != "withdrawn" && (a.Status != "accepted" || len(a.Coverage) == 0)` и помечать элементы с пустым покрытием через `markUnknownCoverage()`, повторяя поведение `PGStore.MyProjectAssignments`.

#### Scenario: Паритет автоподписок участников и ACL между MemoryStore и PGStore
- **GIVEN** активные акторы `dev-1`, `dev-2`, `dev-3` и посторонний `outsider`
- **WHEN** задача создается от имени `dev-1`, обновляется с назначением `dev-2`, обновляется через `WriteWorkflow` с ревьюером `dev-3` и запрашивается для ограниченных сообщений и страниц действий с `EnforceACL = true`, а проектная задача создается через `PGStore.ResolveProjectTask` от имени `dev-1`
- **THEN** `dev-1`, `dev-2` и `dev-3` присутствуют в `ListTaskSubscriptions` и видят ограниченные сообщения и страницы действий в `MemoryStore`, явно подписанный через `UpsertTaskSubscription` актор также видит ограниченные элементы, тогда как `outsider` их не видит, а `PGStore.ResolveProjectTask` записывает `dev-1@human` в `task_subscriptions`.

#### Scenario: Паритет ErrNotFound против ErrConflict для связи предложения, TaskUUID и синхронизации пинов
- **GIVEN** предзаполненные предложение `P1`, подтвержденный материал `M1` с `viking_uri = "viking://resources/docs/pin.md"` и задача `T1`
- **WHEN** `MemoryStore.CreateTask` привязывает `SourceProposalID = P1` и `PinnedURIs = [M1.VikingURI]`, `MemoryStore.UpdateTask` обновляет `PinnedURIs` на `[]`, а `PGStore.LinkProposalTask` вызывается сначала с несуществующим идентификатором предложения, а затем с предложением, уже привязанным к другой задаче
- **THEN** `MemoryStore.GetProposal(P1).TaskUUID` равен `T1.ID`, `MemoryStore.TaskPins(T1.ID)` содержит `M1` после создания и пуст после обновления, а `PGStore.LinkProposalTask` возвращает `ErrNotFound` для отсутствующего предложения и `ErrConflict` для уже привязанного предложения.

#### Scenario: MyProjectAssignments сканирует задачи по ProjectKey и сохраняет принятые элементы с пустым покрытием
- **GIVEN** задача, созданная напрямую с `ProjectKey = "alpha"` (без вызова `ResolveProjectTask`), и рабочий процесс с принятым (`accepted`) назначением с пустым покрытием, принятым назначением с непустым покрытием, ожидающим (`pending`) назначением и отозванным (`withdrawn`) назначением для `dev-1`
- **WHEN** вызывается `MyProjectAssignments(ctx, "alpha", "dev-1")` для `MemoryStore` и для `PGStore`
- **THEN** оба хранилища возвращают ожидающее (`pending`) назначение и принятое назначение с пустым покрытием (с пометкой неизвестного покрытия) и исключают покрытое принятое и отозванное назначения.
