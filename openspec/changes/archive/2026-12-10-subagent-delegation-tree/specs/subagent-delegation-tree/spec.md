# Spec: subagent-delegation-tree

## ADDED Requirements

### Requirement: Delegation metadata on agent leases
Система MUST поддерживать хранение метаданных делегирования (`parent_worktree_key`, `parent_session_id`, `role`) в `agent_leases` с валидацией формата и защитой от циклов в графе владения.

#### Scenario: Registering a subagent lease with parent reference and role
- **WHEN** агент отправляет `POST /api/v1/leases/heartbeat` с `worktree_key="wt-child"`, `parent_worktree_key="wt-parent"`, `parent_session_id="sess-parent"` и `role="spec-writer"`
- **THEN** сервер сохраняет lease с указанными `parent_worktree_key`, `parent_session_id` и `role` и возвращает их в ответе `200 OK`

#### Scenario: Rejecting self-referential or cyclic parent_worktree_key
- **WHEN** агент отправляет `POST /api/v1/leases/heartbeat` с `parent_worktree_key`, равным собственному `worktree_key`, или образующим цикл среди активных leases
- **THEN** сервер отклоняет запрос со статусом `422 Unprocessable Entity` и не изменяет состояние хранения

#### Scenario: Filtering leases by parent_worktree_key
- **WHEN** клиент запрашивает `GET /api/v1/leases?parent_worktree_key=wt-parent`
- **THEN** сервер возвращает только активные leases, у которых `parent_worktree_key == "wt-parent"`

### Requirement: CLI registration and tree display of sub-leases
CLI `ctx agent lease` MUST позволять регистрировать дочерний lease с привязкой к родителю и отображать иерархию активных leases в текстовом выводе.

#### Scenario: Registering subagent lease via CLI flags or environment
- **WHEN** субагент выполняет `ctx agent lease register --task <id> --role reviewer --parent-key wt-parent --parent-session sess-parent` (или при установленных `SDD_PARENT_WORKTREE_KEY` и `SDD_PARENT_SESSION_ID`)
- **THEN** CLI отправляет `role="reviewer"`, `parent_worktree_key="wt-parent"` и `parent_session_id="sess-parent"` в `POST /api/v1/leases/heartbeat`

#### Scenario: Listing leases as a delegation tree
- **WHEN** пользователь выполняет `ctx agent lease list` при наличии активного родительского lease и его дочерних sub-leases
- **THEN** CLI выводит дочерние leases с отступом под родительским lease с указанием их роли, а при `--json` возвращает плоский JSON-массив с полями `parent_worktree_key`, `parent_session_id` и `role`

### Requirement: Delegation tree rendering on /agents
Веб-страница `GET /agents` MUST группировать активные leases в дерево делегирования родитель -> субагенты и сохранять доступность фильтров и операторских действий для субагентов.

#### Scenario: Nesting active sub-leases under their parent card
- **WHEN** пользователь открывает `GET /agents` при наличии активного родительского lease и одного или нескольких активных дочерних leases
- **THEN** дочерние leases рендерятся во вложенном блоке sub-leases внутри карточки родителя с отображением роли, статуса, фазы, heartbeat и формы освобождения (при наличии прав)

#### Scenario: Filtering preserves parent context for matching subagents
- **WHEN** пользователь открывает `GET /agents?filter=waiting` и ожидающий ответа статус (`waiting_human`) есть только у дочернего sub-lease
- **THEN** счетчик вкладки `Ждут ответа` включает этот субагент, а в списке отображается родительская карточка с вложенным ожидающим sub-lease

#### Scenario: Orphaned subagent lease after parent release
- **WHEN** родительский lease освобожден или истек, а дочерний sub-lease остается активным
- **THEN** на `GET /agents` дочерний lease отображается как самостоятельная карточка верхнего уровня с пометкой о неактивном родителе и полным набором действий оператора
