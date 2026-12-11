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

### Requirement: Atomic Multi-Write Transactions for Task Creation
`PGStore.CreateTask` SHALL execute active assignee validation, automatic `ticket_key` allocation, task insertion, optional proposal-task linking, `task_material_pins` insertion, and participant `task_subscriptions` upserts (`created_by` and `assignee_actor_id`) within a single `pgx.Tx` using `s.q.WithTx(tx)`. `PGStore.CreateTask` MUST NOT rely on a post-insert compensating `DELETE` for proposal linking; if any write in the sequence fails, the transaction MUST roll back so no partial task, pin, or subscription rows persist.

#### Scenario: CreateTask rolls back task, pins, and subscriptions on proposal link failure
- **GIVEN** a PostgreSQL 17 database with an active actor `dev-1`, a confirmed material with `viking_uri = "viking://resources/docs/tx.md"`, and a proposal `P1` already linked to an existing task `T0` (or a nonexistent proposal ID)
- **WHEN** `PGStore.CreateTask` is called with `CreatedBy = "dev-1"`, `PinnedURIs = ["viking://resources/docs/tx.md"]`, and `SourceProposalID = P1` (or the nonexistent proposal ID)
- **THEN** `PGStore.CreateTask` returns `ErrConflict` for the already-linked proposal and `ErrNotFound` for the missing proposal, and zero new rows exist in `tasks`, `task_material_pins`, or `task_subscriptions` for the aborted task

### Requirement: Fail-Closed Cursor and Serialization Error Propagation in Recovery Snapshots
When capturing `materials` and `specs` inside `PGStore.CreateRecoverySnapshot`, the store SHALL check `mRows.Err()` and `sRows.Err()` before closing each cursor and MUST return any cursor iteration error without committing the snapshot transaction. When serializing present recovery item payloads for `recovery_snapshot_items`, `PGStore.CreateRecoverySnapshot` MUST propagate `json.Marshal` errors and roll back the transaction rather than ignoring marshaling failures.

#### Scenario: CreateRecoverySnapshot propagates cursor and marshal errors
- **GIVEN** a `PGStore` recovery snapshot operation where either cursor iteration terminates with an error or a recovery item value cannot be serialized with `json.Marshal`
- **WHEN** `PGStore.CreateRecoverySnapshot` (or its item serialization helper) runs
- **THEN** the error is returned fail-closed and no committed `recovery_snapshots`, `recovery_leases`, or `recovery_snapshot_items` rows are left behind

### Requirement: Fail-Closed Error Propagation on Deduplicated Source Version Commits
When `PGStore.CommitSourceVersion` detects an existing `publication_intents` row matching `in.TransitionKey`, it SHALL propagate errors returned by `getURIOwnershipTx`, event row lookup/JSON unmarshaling (excluding `pgx.ErrNoRows`), `tx.Commit`, `GetMaterial`, and (when `in.SpecSlug != ""`) `GetSpecByRepoSlug` instead of discarding those errors and returning `Deduplicated: true` with nil entities.

#### Scenario: CommitSourceVersion deduplication path propagates store errors
- **GIVEN** a PostgreSQL 17 database containing a `publication_intents` row for `transition_key = "k-dedup"` whose referenced `uri_ownership` row, material, or requested spec lookup fails (or whose transaction context is canceled before commit/read)
- **WHEN** `PGStore.CommitSourceVersion` is called with `TransitionKey = "k-dedup"`
- **THEN** `PGStore.CommitSourceVersion` returns a non-nil error and a nil `*AtomicIngestResult` rather than silently returning `Deduplicated: true` with a nil `Material` or `Spec`

### Requirement: Wave 1-3 MemoryStore and PGStore Parity for Subscriptions, Foreign Keys, Pins, and Project Assignments
`MemoryStore` and `PGStore` SHALL maintain parity across Wave 1-3 data-model behaviors:
- `MemoryStore` SHALL auto-subscribe human participants via `ensureHumanTaskSubscriptionLocked` in `CreateTask` (`created_by`, `assignee_actor_id`), `UpdateTask` (`assignee_actor_id`), and `WriteWorkflow` (assignment assignees and pending reviewer), and `MemoryStore.canActorViewTaskLocked` SHALL grant restricted visibility when the actor has a subscription in `m.taskSubscriptions[taskID]`.
- `PGStore.ResolveProjectTask` SHALL auto-subscribe the creating actor via `ensureHumanTaskSubscription` inside its transaction.
- `MemoryStore.CreateTask` with `SourceProposalID` SHALL set `m.proposals[id].TaskUUID` to the new task ID, and `PGStore.LinkProposalTask` SHALL return `ErrNotFound` when the proposal or task does not exist and `ErrConflict` when already linked to a different task or proposal.
- `MemoryStore` SHALL synchronize `m.pins[taskID]` with matching seeded materials whenever `PinnedURIs` is provided on `CreateTask` or updated via `UpdateTask`.
- `MemoryStore.MyProjectAssignments` SHALL scan `m.tasks` by `t.ProjectKey` (not solely `m.projectTasks`), include assignments matching `a.Assignee == actor && a.Status != "withdrawn" && (a.Status != "accepted" || len(a.Coverage) == 0)`, and mark empty-coverage items via `markUnknownCoverage()`, matching `PGStore.MyProjectAssignments`.

#### Scenario: Participant auto-subscriptions and ACL parity across MemoryStore and PGStore
- **GIVEN** active actors `dev-1`, `dev-2`, `dev-3`, and `outsider`
- **WHEN** a task is created by `dev-1`, updated to assign `dev-2`, updated via `WriteWorkflow` with reviewer `dev-3`, and queried for restricted messages and action pages with `EnforceACL = true`, and a project task is created via `PGStore.ResolveProjectTask` by `dev-1`
- **THEN** `dev-1`, `dev-2`, and `dev-3` appear in `ListTaskSubscriptions` and can view restricted task messages/action pages in `MemoryStore`, an explicitly subscribed actor via `UpsertTaskSubscription` can also view restricted items while `outsider` cannot, and `PGStore.ResolveProjectTask` records `dev-1@human` in `task_subscriptions`

#### Scenario: Proposal link ErrNotFound vs ErrConflict, proposal TaskUUID, and pin sync parity
- **GIVEN** a seeded proposal `P1`, a seeded confirmed material `M1` with `viking_uri = "viking://resources/docs/pin.md"`, and a task `T1`
- **WHEN** `MemoryStore.CreateTask` links `SourceProposalID = P1` and `PinnedURIs = [M1.VikingURI]`, `MemoryStore.UpdateTask` updates `PinnedURIs` to `[]`, and `PGStore.LinkProposalTask` is called first with a nonexistent proposal ID and then with a proposal already linked to another task
- **THEN** `MemoryStore.GetProposal(P1).TaskUUID` equals `T1.ID`, `MemoryStore.TaskPins(T1.ID)` contains `M1` after create and is empty after update, and `PGStore.LinkProposalTask` returns `ErrNotFound` for the missing proposal and `ErrConflict` for the already-linked proposal

#### Scenario: MyProjectAssignments scans tasks by ProjectKey and keeps empty-coverage accepted items
- **GIVEN** a task created directly with `ProjectKey = "alpha"` (without calling `ResolveProjectTask`) and a workflow containing an `accepted` assignment with empty coverage, an `accepted` assignment with non-empty coverage, a `pending` assignment, and a `withdrawn` assignment for `dev-1`
- **WHEN** `MyProjectAssignments(ctx, "alpha", "dev-1")` is called on both `MemoryStore` and `PGStore`
- **THEN** both backends return the `pending` assignment and the empty-coverage `accepted` assignment (with unknown coverage marked) and exclude the covered `accepted` and `withdrawn` assignments
