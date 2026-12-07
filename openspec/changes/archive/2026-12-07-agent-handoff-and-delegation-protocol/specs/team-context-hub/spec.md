# Capability: team-context-hub

## ADDED Requirements

### Requirement: Управление мейнтейнерами возможностей (MAINTAINERS) с проверкой human-only на мутации
The system SHALL expose read-only `GET /api/v1/maintainers` and `GET /api/v1/maintainers/resolve` for authenticated actors and agents, and SHALL enforce `RoleAdmin` together with human executor identity (`requireHumanExecutor`) on `PUT /api/v1/maintainers/{capability}` and `DELETE /api/v1/maintainers/{capability}`, with full parity between `PGStore` and `MemoryStore` and metadata-only `audit_events` logging.

#### Scenario: Администратор-человек назначает, просматривает и удаляет мейнтейнера, а агент получает 403 на мутации
- **GIVEN** в `control-plane` зарегистрированы активные участники `admin-1` (`admin`) и `dev-2` (`developer`)
- **WHEN** `admin-1` с человеческим исполнителем вызывает `PUT /api/v1/maintainers/action-pages` с `reviewer_actor_id=dev-2`, затем агент вызывает `GET /api/v1/maintainers` и пытается вызвать `PUT` или `DELETE /api/v1/maintainers/action-pages`
- **THEN** `PUT` и `DELETE` от человека-администратора выполняются успешно и пишут `audit_events`, `GET /api/v1/maintainers` возвращает актуальный список мейнтейнеров, а попытка мутации от агентского исполнителя отклоняется со статусом `403 Forbidden`

### Requirement: Хранилище и жизненный цикл task_handoffs с атомарным переводом владения
The system SHALL persist `task_handoffs` via reversible timestamp migration `20261207210000_handoff_and_delegation.sql` (Up and Down) and `schema.sql` with parity across `PGStore` and `MemoryStore`, enforcing transitions `open -> accepted -> completed` and `open -> declined`, atomically transferring `tasks.assignee_actor_id` (and bumping `tasks.revision`) on `accept`, and safely transferring or releasing the previous owner's `agent_lease` when `transfer_lease=true` without modifying active leases owned by unrelated third parties.

#### Scenario: Принятие handoff атомарно переводит assignee задачи и освобождает/передает аренду прежнего владельца
- **GIVEN** задача назначена на `dev-1`, активная аренда `agent_leases` на `wt-1` принадлежит `dev-1`, и создан открытый `handoff` на `dev-2` с `worktree_key=wt-1` и `transfer_lease=true`
- **WHEN** `dev-2` вызывает `POST /api/v1/handoffs/{id}/accept`, а затем пытается повторно принять или отклонить тот же `handoff`
- **THEN** `handoff` переходит в статус `accepted`, `tasks.assignee_actor_id` атомарно становится `dev-2` с увеличенным `revision`, аренда `dev-1` на `wt-1` передается принимающей сессии либо освобождается, а повторный невалидный переход возвращает `409 Conflict`

#### Scenario: Отклонение handoff сохраняет прежнего владельца и аренду
- **GIVEN** создан открытый `handoff` от `dev-1` к `dev-2` с `transfer_lease=true`
- **WHEN** `dev-2` вызывает `POST /api/v1/handoffs/{id}/decline`
- **THEN** `handoff` переходит в статус `declined`, а `tasks.assignee_actor_id` и `agent_leases` остаются без изменений

### Requirement: Ограниченный меж-агентный consult и черновик ответа draft_answer
The system SHALL extend `task_messages` with kinds `consult` and `draft_answer` and columns `hop_count`, `delegation_root_id`, and `action_page_id`, enforcing `max_hops = 2`, cycle rejection, self-consult rejection, and a dedicated hourly consult quota (`10/hour`) for `consult` without modifying task ownership or leases, and automatically creating a linked `L2` `signoff` ActionPage in the resolved human signer's `/inbox` for `draft_answer`.

#### Scenario: Цепочка consult ограничена 2 шагами, защищена от циклов и имеет часовую квоту
- **GIVEN** агент `dev-1` отправляет `consult` к `dev-2` (`hop_count=1`), а `dev-2` пересылает `consult` к `dev-3` (`hop_count=2`)
- **WHEN** `dev-3` пытается создать третий `consult` по той же цепочке или вернуть `consult` обратно на `dev-1`
- **THEN** запрос отклоняется fail-closed со статусом `422 Unprocessable Entity` (превышение `max_hops=2` или обнаружение цикла), а превышение часовой квоты `consult` возвращает `429 Too Many Requests`

#### Scenario: draft_answer создает L2 ActionPage для подписи мейнтейнером и не может быть подписан агентом
- **GIVEN** для возможности `action-pages` назначен мейнтейнер `dev-2`, а агент отправляет `POST /api/v1/tasks/{id}/messages` с `kind=draft_answer` и `capability=action-pages`
- **WHEN** сообщение проходит fail-closed проверку секретов и сохраняется
- **THEN** система создает `L2` ActionPage (`kind=signoff`, `recipient_actor_id=dev-2`), связывает `task_messages.action_page_id` с этой страницей, возвращает `action_page_id` и `action_page_url`, а попытка агента ответить на страницу отклоняется со статусом `403 Forbidden`
