# Capability: action-pages

## ADDED Requirements

### Requirement: Управление MAINTAINERS в Go SSR UI на /specs
The system SHALL render the current capability maintainers table on `/specs` for all authenticated users, and SHALL render cookie+CSRF protected HTML forms (`POST /specs/maintainers` and `POST /specs/maintainers/delete`) exclusively for human administrators (`RoleAdmin`), rejecting non-admin or invalid-CSRF submissions with `403 Forbidden`.

#### Scenario: Администратор назначает и удаляет мейнтейнера через /specs, а обычный разработчик видит таблицу только для чтения
- **GIVEN** аутентифицированные браузерные сессии администратора `admin-1` и разработчика `dev-2`
- **WHEN** `admin-1` открывает `/specs` и отправляет форму `POST /specs/maintainers` с валидным `csrf_token`, а `dev-2` открывает `/specs` и пытается отправить `POST /specs/maintainers`
- **THEN** запрос `admin-1` сохраняет мейнтейнера и перенаправляет `303 See Other` на `/specs`, в таблице отображается новый мейнтейнер, `dev-2` видит таблицу без формы редактирования, а прямой `POST` от `dev-2` отклоняется со статусом `403 Forbidden`

### Requirement: Отображение и обработка handoff и черновиков draft_answer в /inbox и /t/{task_id}
The system SHALL display pending `handoff` requests addressed to the viewer in `/inbox` and full handoff lifecycle cards on `/t/{task_id}` with cookie+CSRF human action controls (`Принять`, `Завершить`, `Отклонить`) authorized by participant role, and SHALL display `draft_answer` signoff ActionPages in `/inbox` at gate level `L2` with a link back to the task thread.

#### Scenario: Человек принимает передачу задачи из /t/{task_id} и видит черновик ответа L2 в /inbox
- **GIVEN** на `dev-2` открыт `handoff` по задаче `T1` и создан `draft_answer` (связанный с `L2` ActionPage)
- **WHEN** `dev-2` открывает `/inbox` и `/t/{T1}`, а затем отправляет HTML-форму принятия передачи с валидным `csrf_token`
- **THEN** в `/inbox` отображаются открытый `handoff` и страница подписи `L2`, форма принятия на `/t/{T1}` переводит `handoff` в `accepted`, обновляет владельца задачи и перенаправляет `303 See Other` обратно на `/t/{T1}`
