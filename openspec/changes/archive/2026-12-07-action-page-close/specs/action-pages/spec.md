# Capability: action-pages

## ADDED Requirements

### Requirement: Закрытие неактуальной открытой страницы действия без подделки ответа человека
When the page creator or an `admin` calls `POST /api/v1/pages/{id}/close`, `control-plane` SHALL enforce audience ACL before revealing existence, verify creator or `admin` authorization (denying `viewer` and unrelated `member` actors with `403 Forbidden`), scan `reason` fail-closed for secrets and PII, atomically transition an `open` page to `closed` (idempotently returning an already `closed` page and rejecting an already `answered` page with `409 Conflict`), remove `closed` pages from `/inbox?scope=mine` and `/inbox?scope=waiting`, render a read-only closed banner on `/p/{id}` without choice controls, and display the closed status in `/inbox?scope=all` and `/t/{task_id}`.

#### Scenario: Создатель закрывает устаревшую страницу после ответа в чате, а отвеченную страницу закрыть нельзя
- **GIVEN** открытая страница `ActionPage` `P1` (создана `dev-1`) и уже отвеченная страница `P2`
- **WHEN** `dev-1` вызывает `POST /api/v1/pages/{P1}/close` с безопасной причиной, а затем пытается закрыть `P2` и отправить ответ на `POST /p/{P1}/respond`
- **THEN** `P1` переходит в `status=closed` (повторный close идемпотентен), исчезает из `/inbox?scope=mine`, отображается с бейджем `Закрыт` в `/inbox?scope=all` и `/t/{task_id}` и без формы выбора на `/p/{P1}`, `POST /p/{P1}/respond` отклоняется с `409 Conflict`, а закрытие уже отвеченной `P2` отклоняется с `409 Conflict`.

#### Scenario: Контроль прав, fail-closed скан и отсутствие existence oracle при закрытии страницы
- **GIVEN** открытая `restricted`-страница `P_restr` (создана `dev-1` для `admin-1`) и командная страница `P_team` (создана `dev-1`)
- **WHEN** чужой `dev-2` пытается закрыть `P_restr` или `P_team`, `viewer` пытается закрыть `P_team`, или `dev-1` передает секрет/PII в `reason`
- **THEN** `dev-2` получает `404 Not Found` на `P_restr` и `403 Forbidden` на `P_team`, `viewer` получает `403 Forbidden`, а `reason` с PII/секретом отклоняется с `422 Unprocessable Entity` без изменения страницы.
