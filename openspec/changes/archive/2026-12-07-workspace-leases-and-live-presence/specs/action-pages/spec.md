# Delta: action-pages

## ADDED Requirements

### Requirement: Живая панель активных агентов в Go SSR `/inbox` и `/tasks` с соблюдением ACL
When an authenticated user opens `GET /inbox` or `GET /tasks` while active unexpired `agent_leases` exist, `control-plane` SHALL render a compact pure-Go SSR `"Активные агенты"` panel showing each agent's resolved actor name, executor badge, logical `worktree_key`/branch, SDD phase, state (`working`, `waiting_human`, `idle`), conflict summary, and a direct link to an open `/p/{id}` page ONLY when the viewer passes audience ACL for that page, and SHALL provide a CSRF-protected `POST /leases/release` control for the owner's own leases or `RoleAdmin`.

#### Scenario: Панель активных агентов показывает статус ожидания с ACL-проверенной ссылкой на /p/{id}
- **GIVEN** активный lease `dev-1` (`agy`, `state=waiting_human`) привязан к открытой `restricted` странице `P1` (видимой `dev-1` и `admin-1`, но скрытой от `dev-2`)
- **WHEN** `dev-1` и `dev-2` открывают `GET /inbox` и `GET /tasks` в браузере с `sdd_session`
- **THEN** оба видят панель `"Активные агенты"` с именем `dev-1`, бейджем `Агент · agy` и статусом ожидания, `dev-1` видит прямую ссылку на `/p/P1` и кнопку `"Освободить"`, а `dev-2` не получает ссылку на скрытую `restricted` страницу и не может освободить чужой lease.
