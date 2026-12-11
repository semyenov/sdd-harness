# Спецификация: subagent-delegation-tree

## Requirements

### Requirement: Метаданные делегирования в lease-записях агентов
Система MUST поддерживать хранение метаданных делегирования (`parent_worktree_key`, `parent_session_id`, `role`) в `agent_leases` с валидацией формата и защитой от циклов в графе владения.

#### Scenario: Регистрация lease субагента со ссылкой на родителя и ролью
- **WHEN** агент отправляет `POST /api/v1/leases/heartbeat` с `worktree_key="wt-child"`, `parent_worktree_key="wt-parent"`, `parent_session_id="sess-parent"` и `role="spec-writer"`
- **THEN** сервер сохраняет lease с указанными `parent_worktree_key`, `parent_session_id` и `role` и возвращает их в ответе `200 OK`

#### Scenario: Отклонение самоссылающегося или циклического parent_worktree_key
- **WHEN** агент отправляет `POST /api/v1/leases/heartbeat` с `parent_worktree_key`, равным собственному `worktree_key`, или образующим цикл среди активных leases
- **THEN** сервер отклоняет запрос со статусом `422 Unprocessable Entity` и не изменяет состояние хранения

#### Scenario: Фильтрация leases по parent_worktree_key
- **WHEN** клиент запрашивает `GET /api/v1/leases?parent_worktree_key=wt-parent`
- **THEN** сервер возвращает только активные leases, у которых `parent_worktree_key == "wt-parent"`

### Requirement: Регистрация через CLI и отображение дерева дочерних leases
CLI `ctx agent lease` MUST позволять регистрировать дочерний lease с привязкой к родителю и отображать иерархию активных leases в текстовом выводе.

#### Scenario: Регистрация lease субагента через флаги CLI или переменные окружения
- **WHEN** субагент выполняет `ctx agent lease register --task <id> --role reviewer --parent-key wt-parent --parent-session sess-parent` (или при установленных `SDD_PARENT_WORKTREE_KEY` и `SDD_PARENT_SESSION_ID`)
- **THEN** CLI отправляет `role="reviewer"`, `parent_worktree_key="wt-parent"` и `parent_session_id="sess-parent"` в `POST /api/v1/leases/heartbeat`

#### Scenario: Вывод списка leases в виде дерева делегирования
- **WHEN** пользователь выполняет `ctx agent lease list` при наличии активного родительского lease и его дочерних sub-leases
- **THEN** CLI выводит дочерние leases с отступом под родительским lease с указанием их роли, а при `--json` возвращает плоский JSON-массив с полями `parent_worktree_key`, `parent_session_id` и `role`

### Requirement: Отображение дерева делегирования на странице /agents
Веб-страница `GET /agents` MUST группировать активные leases в дерево делегирования родитель -> субагенты и сохранять доступность фильтров и операторских действий для субагентов.

#### Scenario: Вложение активных дочерних leases в карточку родителя
- **WHEN** пользователь открывает `GET /agents` при наличии активного родительского lease и одного или нескольких активных дочерних leases
- **THEN** дочерние leases рендерятся во вложенном блоке sub-leases внутри карточки родителя с отображением роли, статуса, фазы, heartbeat и формы освобождения (при наличии прав)

#### Scenario: Фильтрация сохраняет родительский контекст для подходящих субагентов
- **WHEN** пользователь открывает `GET /agents?filter=waiting` и ожидающий ответа статус (`waiting_human`) есть только у дочернего sub-lease
- **THEN** счетчик вкладки `Ждут ответа` включает этот субагент, а в списке отображается родительская карточка с вложенным ожидающим sub-lease

#### Scenario: Осиротевший lease субагента после освобождения родителя
- **WHEN** родительский lease освобожден или истек, а дочерний sub-lease остается активным
- **THEN** на `GET /agents` дочерний lease отображается как самостоятельная карточка верхнего уровня с пометкой о неактивном родителе и полным набором действий оператора
