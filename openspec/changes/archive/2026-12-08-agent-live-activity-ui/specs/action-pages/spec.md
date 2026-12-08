# Capability: action-pages

## MODIFIED Requirements

### Requirement: Живая панель активных агентов в Go SSR `/inbox` и `/tasks` с соблюдением ACL
When an authenticated user opens `GET /inbox` or `GET /tasks` while active unexpired `agent_leases` exist, `control-plane` SHALL render a compact 1-line `"Активные агенты"` summary strip above the queue showing the count of active agents, the count of waiting agents with direct ACL-verified links to open `/p/{id}` pages (only when the viewer passes audience ACL for that page), and explicit conflict summaries when present, and SHALL place the detailed per-agent rows inside a native collapsed-by-default `<details>` element showing resolved actor name, executor badge, state, localized Russian SDD phase (`Спецификация`, `Реализация`, `Ревью`), linked task `TicketKey`/`TaskTitle` when `task_id` is set, safe `activity_summary`, `task_progress` (`N/M`), the latest ACL-verified L0 `status_note` for that task (strictly checked via `canAccessTaskMail` and truncated to 140 runes), logical `worktree_key`/branch, relative heartbeat time (`только что`, `N сек назад`, `N мин назад`, `N ч назад`) with exact UTC timestamp in `title="..."`, thread link, and the CSRF-protected `POST /leases/release` `"Освободить"` control for the owner or `RoleAdmin`. On `GET /tasks`, each task card with an active lease SHALL also render a compact badge with agent progress and current activity summary when present.

#### Scenario: Компактная 1-строчная сводка и человекочитаемые детали активного агента в `/inbox` и `/tasks`
- **GIVEN** активный lease `dev-1` (`agy`, `phase=implement`, `state=working`, `activity_summary="edit_file internal/api/agent_leases.go"`, `task_progress="2/6"`, heartbeat 15 секунд назад) привязан к задаче `T1` (`SDD-42`, `"Улучшить статус агентов"`) с командной L0-заметкой `status_note` `"Завершаю миграцию agent_leases"`
- **WHEN** `dev-1` открывает `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** на обеих страницах отображается компактная полоса `"Активные агенты"` с нативным `<details>` (без атрибута `open`), содержащим `Developer 1`, `Агент · agy`, локализованную фазу `Реализация` (без сырого `phase=implement`), `SDD-42`, `2/6`, `edit_file internal/api/agent_leases.go`, текст `Завершаю миграцию agent_leases`, относительное время heartbeat с точным UTC в `title="..."`, ссылку на тред и кнопку `"Освободить"`.

#### Scenario: Строгая ACL-фильтрация `status_note` и `restricted` страницы `/p/{id}` в панели активных агентов
- **GIVEN** активный lease `dev-1` (`agy`, `state=waiting_human`, с конфликтом) привязан к задаче `T1`, открытой `restricted` странице `P1` (видимой `dev-1` и `admin-1`, но скрытой от `dev-2`) и имеет свежую `restricted` заметку `status_note` `"Приватный статус только для dev-1"` (недоступную `dev-2`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** `dev-1` видит прямую ссылку на `/p/P1`, текст `status_note` и кнопку `"Освободить"`, а `dev-2` не видит ни ссылку на скрытую страницу `/p/P1`, ни текст `restricted` `status_note`, и не получает кнопку `"Освободить"` для чужого lease.

#### Scenario: Бейдж прогресса и текущей активности агента в карточке задачи на `/tasks`
- **GIVEN** задача `T1` имеет активный lease с `task_progress="3/5"` и `activity_summary="run_command go test"`
- **WHEN** авторизованный участник открывает `GET /tasks`
- **THEN** карточка задачи `T1` отображает бейдж активного агента вместе с прогрессом `3/5` и краткой текущей активностью `run_command go test`.
